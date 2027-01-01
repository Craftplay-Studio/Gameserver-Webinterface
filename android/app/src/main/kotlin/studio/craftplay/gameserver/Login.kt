package studio.craftplay.gameserver

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import org.json.JSONException

@Composable
fun Login(model: Model) {
    val before = model.suggestion
    var address by rememberSaveable { mutableStateOf(before?.host.orEmpty()) }
    var name by rememberSaveable { mutableStateOf(before?.name.orEmpty()) }
    var password by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var pin by rememberSaveable { mutableStateOf(before?.pin.orEmpty()) } // confirmed for [pinFor]
    var pinFor by rememberSaveable { mutableStateOf(before?.url.orEmpty()) }
    var found by remember { mutableStateOf<Pair<String, Brand>?>(null) } // the address that was checked
    var strange by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    fun pinOf(url: String) = if (pinFor == url) pin else ""

    suspend fun check(): Brand? {
        val url = cleanAddress(address)
        if (url == null) {
            error = "Bitte gib die Adresse deines Webinterface ein, zum Beispiel gameserver.example.com."
            return null
        }
        found?.let { if (it.first == url) return it.second }
        try {
            val answer = Api(url, pinOf(url)).get("hello")
            if (answer.optString("app") != "gameserver-webinterface") throw ApiError("Unter dieser Adresse läuft kein Gameserver-Webinterface.")
            if (answer.getInt("api") > API_VERSION) throw ApiError("Diese App ist zu alt für das Webinterface. Bitte installiere die neue Version.")
            return Brand(answer.getJSONObject("brand")).also {
                found = url to it
                error = ""
            }
        } catch (e: ApiError) {
            error = e.message.orEmpty()
        } catch (e: UnknownCertificate) {
            strange = e.fingerprint
        } catch (_: JSONException) {
            error = "Unter dieser Adresse läuft kein Gameserver-Webinterface."
        }
        return null
    }

    fun work(job: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                job()
            } finally {
                busy = false
            }
        }
    }

    fun login() = work {
        error = ""
        val brand = check() ?: return@work
        if (name.isBlank() || password.isEmpty()) {
            error = "Bitte gib Benutzername und Passwort ein."
            return@work
        }
        val url = cleanAddress(address)!!
        try {
            model.login(url, pinOf(url), brand, name.trim(), password, code.trim())
        } catch (e: ApiError) {
            error = e.message.orEmpty()
            code = ""
        } catch (e: UnknownCertificate) {
            strange = e.fingerprint
        }
    }

    val cancel = model.accounts.isNotEmpty()
    BackHandler(cancel) { model.adding = false }
    Column(
        Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding().imePadding().verticalScroll(rememberScrollState()).padding(28.dp, 36.dp),
        Arrangement.Center, Alignment.CenterHorizontally,
    ) {
        Column(Modifier.widthIn(max = 420.dp), Arrangement.spacedBy(14.dp), Alignment.CenterHorizontally) {
            val brand = found?.second ?: Brand()
            Logo(null, brand, 64)
            Text(brand.name, style = MaterialTheme.typography.headlineLarge, textAlign = TextAlign.Center)
            Hint("Mit deinem Webinterface verbinden", Modifier.padding(bottom = 10.dp))
            Field(
                "Adresse", address, Modifier.onFocusChanged { if (!it.isFocused && address.isNotBlank() && found == null && error.isEmpty() && strange == null) work { check() } },
                placeholder = "gameserver.example.com", type = KeyboardType.Uri,
            ) {
                address = it
                found = null
                error = ""
            }
            if (found != null) Hint(if (pinOf(found!!.first).isEmpty()) "Verbindung ist sicher." else "Verbindung ist sicher, mit dem von dir bestätigten Zertifikat.", Modifier.fillMaxWidth(), Ink.ok)
            Field("Benutzername", name) { name = it }
            Field("Passwort", password, secret = true) { password = it }
            Field("Code aus der Authentifikator-App", code, hint = "Nur nötig, wenn du ihn eingerichtet hast. Administratoren brauchen ihn immer.", type = KeyboardType.Number, last = true, onDone = ::login) { code = it }
            if (error.isNotEmpty()) Message(error)
            Action("Anmelden", Modifier.fillMaxWidth(), Kind.Main, busy = busy, onClick = ::login)
            Row {
                if (cancel) TextButton({ model.adding = false }) { Text("Abbrechen", color = Ink.text) }
                TextButton({
                    work {
                        error = ""
                        if (check() == null) return@work
                        if (name.isBlank()) {
                            error = "Gib oben deinen Benutzernamen oder deine E-Mail-Adresse ein und tippe noch einmal auf „Passwort vergessen?“."
                            return@work
                        }
                        val url = cleanAddress(address)!!
                        try {
                            model.say(Api(url, pinOf(url)).post("forgot", "name" to name.trim()).optString("ok"))
                        } catch (e: ApiError) {
                            error = e.message.orEmpty()
                        } catch (e: UnknownCertificate) {
                            strange = e.fingerprint
                        }
                    }
                }) { Text("Passwort vergessen?", color = MaterialTheme.colorScheme.secondary) }
            }
        }
    }

    strange?.let { print ->
        val changed = pinOf(cleanAddress(address).orEmpty()).isNotEmpty()
        AlertDialog(
            onDismissRequest = { strange = null },
            title = { Text(if (changed) "Das Zertifikat hat sich geändert" else "Unbekanntes Zertifikat", style = MaterialTheme.typography.titleLarge) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState()), Arrangement.spacedBy(10.dp)) {
                    Text(
                        if (changed) "Das kann an einem neuen Zertifikat liegen, aber auch daran, dass sich jemand dazwischenschaltet. Frage im Zweifel den Administrator."
                        else "Das Webinterface benutzt ein selbst erstelltes Zertifikat. Vergleiche den Fingerabdruck mit dem, den dir der Administrator nennt.",
                    )
                    Text(print, fontFamily = FontFamily.Monospace, color = Ink.muted, style = MaterialTheme.typography.bodySmall)
                }
            },
            confirmButton = {
                TextButton({
                    pin = print
                    pinFor = cleanAddress(address).orEmpty()
                    strange = null
                    work { check() }
                }) { Text("Diesem Zertifikat vertrauen", color = if (changed) Ink.bad else MaterialTheme.colorScheme.primary) }
            },
            dismissButton = { TextButton({ strange = null }) { Text("Abbrechen", color = Ink.text) } }, containerColor = Ink.soft,
        )
    }
}

/** After the first login with the password of the administrator. */
@Composable
fun FirstPassword(model: Model) = Column(Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding().imePadding().verticalScroll(rememberScrollState())) {
    Top("Eigenes Passwort", "Bitte ersetze zuerst das Startpasswort.")
    Column(Modifier.padding(20.dp, 6.dp), Arrangement.spacedBy(14.dp)) {
        PasswordForm(model)
        TextButton({ model.logout() }) { Text("Abmelden", color = Ink.text) }
    }
}
