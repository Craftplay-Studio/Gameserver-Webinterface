package studio.craftplay.gameserver

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import kotlinx.coroutines.launch

@Composable
fun OwnScreen(model: Model) {
    val account = model.current!!
    var page by rememberSaveable(account.id) { mutableStateOf("") }
    var own by remember(account.id) { mutableStateOf<Own?>(null) }
    suspend fun load() {
        model.ask { Own(it.get("account")) }?.let { own = it }
    }
    LaunchedEffect(account.id, page) { load() }
    BackHandler(page.isNotEmpty()) { page = "" }
    val o = own
    Column(Modifier.fillMaxSize().statusTop().verticalScroll(rememberScrollState())) {
        val title = mapOf("password" to "Passwort", "email" to "E-Mail-Adresse", "app" to "Authentifikator", "sftp" to "SFTP-Zugang", "phones" to "Angemeldete Geräte")[page]
        if (title == null) Top("Mein Konto", "${account.name} auf ${account.host}") else Top(title, back = { page = "" })
        Column(Modifier.padding(16.dp, 2.dp, 16.dp, 24.dp), Arrangement.spacedBy(12.dp)) {
            Offline(model)
            when {
                title == null -> Overview(model, account, o) { page = it }
                page == "password" -> PasswordForm(model) { page = "" }
                o == null -> if (model.offline == null) Box(Modifier.fillMaxWidth().padding(40.dp), Alignment.Center) { CircularProgressIndicator() }
                page == "email" -> EmailForm(model, o) { page = "" }
                page == "app" -> AuthenticatorPage(model, o) { page = "" }
                page == "sftp" -> SftpPage(model, o) { load() }
                page == "phones" -> PhonesPage(model, o) { load() }
            }
        }
    }
}

@Composable
private fun Overview(model: Model, account: Account, o: Own?, open: (String) -> Unit) {
    var leave by remember { mutableStateOf(false) }
    Entry(Icons.lock, "Passwort", "Ändern") { open("password") }
    Entry(Icons.mail, "E-Mail-Adresse", o?.email.orEmpty()) { open("email") }
    Entry(Icons.check, "Authentifikator", o?.let { if (it.totp) "Eingerichtet" else "Aus" }.orEmpty()) { open("app") }
    if (o == null || o.sftp || o.places.isNotEmpty()) Entry(Icons.file, "SFTP-Zugang", o?.let { if (it.sftp) "Eingeschaltet" else "Aus" }.orEmpty()) { open("sftp") }
    Entry(Icons.phone, "Angemeldete Geräte", o?.phones?.size?.let { if (it == 1) "Nur dieses" else "$it Geräte" }.orEmpty()) { open("phones") }
    Panel {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text("App-Sperre", style = MaterialTheme.typography.titleSmall)
                Hint(if (account.admin) "Für Administratoren immer an. Die App fragt beim Öffnen nach Fingerabdruck, Gesicht oder PIN." else "Beim Öffnen nach Fingerabdruck, Gesicht oder PIN fragen.")
            }
            Switch(account.locked, { model.setLock(it) }, enabled = !account.admin)
        }
    }
    Heading("Konten", Modifier.padding(top = 8.dp))
    model.accounts.forEach { a ->
        val here = a.id == account.id
        Entry(if (here) Icons.check else Icons.person, a.name, "${a.brand.name} · ${a.host}" + if (a.admin) " · Admin" else "", onClick = if (here) null else ({ model.use(a) }))
    }
    Entry(Icons.add, "Konto hinzufügen", "Auch von einem anderen Webinterface") { model.adding = true }
    Entry(Icons.exit, "Abmelden", "Dieses Handy vergisst das Konto", tint = Ink.bad) { leave = true }
    Hint("App ${BuildConfig.VERSION_NAME}" + model.home?.let { ", Webinterface ${it.version}" }.orEmpty(), Modifier.padding(4.dp))
    if (leave) Ask("${account.name} abmelden?", "Für die nächste Anmeldung brauchst du wieder dein Passwort.", "Abmelden", no = { leave = false }) { model.logout() }
}

@Composable
fun PasswordForm(model: Model, done: () -> Unit = {}) {
    var old by remember { mutableStateOf("") }
    var new by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    fun send() = model.send("account/password", "old" to old, "new" to new, "repeat" to again) {
        model.refresh()
        done()
    }
    Field("Bisheriges Passwort", old, secret = true) { old = it }
    Field("Neues Passwort", new, secret = true, hint = "Mindestens 10 Zeichen") { new = it }
    Field("Neues Passwort wiederholen", again, secret = true, last = true, onDone = ::send) { again = it }
    Action("Passwort ändern", Modifier.fillMaxWidth(), Kind.Main, enabled = old.isNotEmpty() && new.length >= 10 && again.isNotEmpty(), onClick = ::send)
    Hint("Alle anderen Anmeldungen werden dabei beendet, auch im Browser.")
}

@Composable
private fun EmailForm(model: Model, o: Own, done: () -> Unit) {
    var email by rememberSaveable { mutableStateOf(o.email) }
    var old by remember { mutableStateOf("") }
    fun send() = model.send("account/email", "email" to email.trim(), "old" to old) { done() }
    Field("Neue E-Mail-Adresse", email, type = KeyboardType.Email, hint = "An sie geht der Link, wenn du dein Passwort vergessen hast.") { email = it }
    Field("Passwort zur Bestätigung", old, secret = true, last = true, onDone = ::send) { old = it }
    Action("E-Mail-Adresse ändern", Modifier.fillMaxWidth(), Kind.Main, enabled = old.isNotEmpty() && email.isNotBlank(), onClick = ::send)
}

@Composable
private fun AuthenticatorPage(model: Model, o: Own, done: () -> Unit) {
    var setup by remember { mutableStateOf<Pair<String, String>?>(null) } // secret and address
    var starting by remember { mutableStateOf(false) }
    var ending by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var old by remember { mutableStateOf("") }
    val context = LocalContext.current
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    val s = setup
    when {
        s != null -> {
            fun send() = model.send("account/app", "code" to code.trim(), "old" to old) { done() }
            Hint("Übernimm den Schlüssel in eine App wie Google Authenticator oder Aegis und gib den angezeigten Code ein." + if (o.totp) " Bis dahin gilt der bisherige Authentifikator weiter." else "")
            Panel {
                Hint("Schlüssel")
                SelectionContainer { Text(s.first.chunked(4).joinToString(" "), fontFamily = FontFamily.Monospace) }
            }
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
                Action("App öffnen", Modifier.weight(1f)) {
                    try {
                        context.startActivity(Intent(Intent.ACTION_VIEW, s.second.toUri()))
                    } catch (_: ActivityNotFoundException) {
                        model.say("Auf diesem Handy gibt es noch keine Authentifikator-App.", true)
                    }
                }
                Action("Kopieren", Modifier.weight(1f)) { scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText("Schlüssel", s.first))) } }
            }
            Field("Code aus der App", code, type = KeyboardType.Number) { code = it }
            Field("Passwort zur Bestätigung", old, secret = true, last = true, onDone = ::send) { old = it }
            Action("Bestätigen", Modifier.fillMaxWidth(), Kind.Main, enabled = code.isNotBlank() && old.isNotEmpty(), onClick = ::send)
        }
        ending -> {
            fun send() = model.send("account/app-off", "old" to old) { done() }
            Hint("Danach reicht für die Anmeldung wieder dein Passwort.")
            Field("Passwort zur Bestätigung", old, secret = true, last = true, onDone = ::send) { old = it }
            Action("Authentifikator abschalten", Modifier.fillMaxWidth(), Kind.Danger, enabled = old.isNotEmpty(), onClick = ::send)
        }
        else -> {
            Hint(if (o.totp) "Bei jeder Anmeldung brauchst du zusätzlich einen Code aus der App." else "Mit einer Authentifikator-App schützt du dein Konto auch dann, wenn jemand dein Passwort kennt.")
            Action(if (o.totp) "Neuen Authentifikator einrichten" else "Authentifikator einrichten", Modifier.fillMaxWidth(), Kind.Main, busy = starting) {
                starting = true
                scope.launch {
                    setup = model.ask(quiet = false) { api -> api.get("account/app").let { it.getString("secret") to it.getString("uri") } }
                    starting = false
                }
            }
            if (o.totp && o.role != "admin") Action("Abschalten", Modifier.fillMaxWidth(), Kind.Danger) { ending = true }
            if (o.role == "admin") Hint("Administratoren können ihn nicht abschalten.")
        }
    }
}

@Composable
private fun SftpPage(model: Model, o: Own, load: suspend () -> Unit) {
    var new by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    var old by remember { mutableStateOf("") }
    var off by remember { mutableStateOf(false) }
    Hint("Mit einem Programm wie FileZilla oder WinSCP lädst du auch große Dateien direkt auf deine Server. Stoppe einen Server, bevor du seine Spielstände änderst.")
    if (o.places.isEmpty()) Message("Im Moment gibt es für dich keinen Server mit dem Recht „Dateien“ auf einem Slave mit SFTP.", bad = false)
    if (o.sftp) o.places.forEach { p ->
        Panel {
            SelectionContainer {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    listOf("Adresse" to p.host, "Port" to "${p.port}", "Benutzername" to o.name, "Passwort" to "dein SFTP-Passwort", "Server" to p.servers.joinToString(), "Fingerabdruck" to p.fingerprint)
                        .filter { it.second.isNotEmpty() }.forEach { (k, v) ->
                            Hint(k)
                            Text(v)
                        }
                }
            }
        }
    }
    if (o.sftp || o.places.isNotEmpty()) {
        fun send() = model.send("account/sftp", "new" to new, "repeat" to again, "old" to old) {
            new = ""
            again = ""
            old = ""
            load()
        }
        Heading(if (o.sftp) "SFTP-Passwort ändern" else "Einschalten")
        Field("Neues Passwort für SFTP", new, secret = true, hint = "Denk dir ein eigenes aus, mindestens 10 Zeichen. Du brauchst es in FileZilla.") { new = it }
        Field("SFTP-Passwort wiederholen", again, secret = true) { again = it }
        Field("Dein Passwort für das Webinterface", old, secret = true, last = true, hint = "Zur Bestätigung", onDone = ::send) { old = it }
        Action(if (o.sftp) "SFTP-Passwort ändern" else "SFTP-Zugang einschalten", Modifier.fillMaxWidth(), Kind.Main, enabled = new.length >= 10 && old.isNotEmpty(), onClick = ::send)
    }
    if (o.sftp) Action("SFTP-Zugang abschalten", Modifier.fillMaxWidth(), Kind.Danger) { off = true }
    if (off) Ask("SFTP abschalten?", "Offene Verbindungen werden getrennt.", "Abschalten", no = { off = false }) { model.send("account/sftp", "off" to "1") { load() } }
}

@Composable
private fun PhonesPage(model: Model, o: Own, load: suspend () -> Unit) {
    Hint("Auf diesen Handys ist die App mit deinem Konto angemeldet. Melde ein verlorenes Gerät hier ab.")
    o.phones.forEach { p ->
        Panel {
            Text(p.name, style = MaterialTheme.typography.titleMedium)
            Hint(if (p.current) "Dieses Handy" else "Zuletzt benutzt ${p.seen}")
            if (!p.current) Action("Abmelden", Modifier.fillMaxWidth().padding(top = 12.dp), Kind.Danger) { model.send("account/device", "id" to "${p.id}") { load() } }
        }
    }
}
