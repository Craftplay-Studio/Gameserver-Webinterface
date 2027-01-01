package studio.craftplay.gameserver

import android.os.Build
import android.os.Bundle
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Snackbar
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity

class MainActivity : FragmentActivity() {
    private val model: Model by viewModels()
    private var asking = false

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(SystemBarStyle.dark(0), SystemBarStyle.dark(Ink.card.toArgb()))
        super.onCreate(savedInstanceState)
        setContent { App(model, ::unlock) }
    }

    override fun onStart() {
        super.onStart()
        model.visible()
        // The list of open apps does not show what is behind the lock.
        if (Build.VERSION.SDK_INT >= 33) setRecentsScreenshotEnabled(model.current?.locked != true)
    }

    override fun onStop() {
        super.onStop()
        if (!isChangingConfigurations) model.hidden()
    }

    /** Asks for the fingerprint, the face or the PIN of the phone. [failed] gets the reason if that is not possible. */
    private fun unlock(failed: (String) -> Unit) {
        if (asking) return
        val how = BIOMETRIC_WEAK or DEVICE_CREDENTIAL
        when (BiometricManager.from(this).canAuthenticate(how)) {
            BiometricManager.BIOMETRIC_SUCCESS, BiometricManager.BIOMETRIC_STATUS_UNKNOWN -> {}
            else -> return failed("Dieses Handy hat keine Bildschirmsperre. Richte in den Einstellungen von Android eine PIN oder einen Fingerabdruck ein.")
        }
        asking = true
        BiometricPrompt(this, ContextCompat.getMainExecutor(this), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                asking = false
                model.unlocked()
            }

            override fun onAuthenticationError(code: Int, text: CharSequence) {
                asking = false
                failed("")
            }
        }).authenticate(
            BiometricPrompt.PromptInfo.Builder().setTitle(getString(R.string.app_name)).setSubtitle("Entsperren, um fortzufahren").setAllowedAuthenticators(how).build(),
        )
    }
}

@Composable
fun App(model: Model, unlock: ((String) -> Unit) -> Unit) {
    val account = model.current
    val brand = account?.brand ?: Brand()
    AppTheme(if (model.adding) Brand().color else brand.color) {
        Surface(Modifier.fillMaxSize(), color = Ink.bg) {
            val snack = remember { SnackbarHostState() }
            val notice = model.notice
            LaunchedEffect(notice) {
                if (notice != null) {
                    snack.showSnackbar(notice.text)
                    if (model.notice === notice) model.notice = null
                }
            }
            Box(Modifier.fillMaxSize()) {
                when {
                    account == null || model.adding && !model.locked -> Login(model)
                    model.locked -> Locked(model, unlock)
                    model.mustChange -> FirstPassword(model)
                    else -> Main(model)
                }
                // At the top, because buttons and the command field are at the bottom. A tap puts it away.
                SnackbarHost(snack, Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(top = 60.dp)) {
                    val bad = notice?.bad == true
                    Snackbar(Modifier.padding(horizontal = 16.dp).clickable { it.dismiss() }, containerColor = if (bad) Ink.badBack else Ink.okBack, contentColor = if (bad) Ink.bad else Ink.ok) {
                        Text(it.visuals.message, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
        }
    }
}

@Composable
private fun Locked(model: Model, unlock: ((String) -> Unit) -> Unit) {
    var why by remember { mutableStateOf("") }
    LaunchedEffect(Unit) { unlock { why = it } }
    Column(Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding().padding(28.dp), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
        Icon(Icons.lock, null, Modifier.size(52.dp), tint = MaterialTheme.colorScheme.primary)
        Text("Gesperrt", style = MaterialTheme.typography.headlineMedium)
        Hint(model.current?.let { "${it.name} auf ${it.host}" }.orEmpty(), Modifier.padding(bottom = 8.dp))
        if (why.isNotEmpty()) Message(why)
        Action("Entsperren", Modifier.fillMaxWidth(), Kind.Main) { unlock { why = it } }
        model.accounts.filter { !it.locked }.forEach { a -> Action("${a.name} auf ${a.host}", Modifier.fillMaxWidth()) { model.use(a) } }
        if (why.isNotEmpty()) Action("Dieses Konto abmelden", Modifier.fillMaxWidth(), Kind.Danger) { model.logout() }
    }
}

@Composable
private fun Main(model: Model) {
    val id = model.server
    if (id != null) {
        BackHandler { model.server = null }
        return ServerScreen(model, id)
    }
    val account = model.current!!
    val items = buildList {
        if (account.admin) add(Triple(Tab.Overview, Icons.home, "Übersicht"))
        add(Triple(Tab.Servers, Icons.servers, "Server"))
        add(Triple(Tab.Own, Icons.person, "Konto"))
    }
    val first = items.first().first
    BackHandler(model.tab != first) { model.tab = first }
    Every(4_000, account.id) { model.refresh() }
    Scaffold(containerColor = Ink.bg, bottomBar = { Bottom(items.map { it.second to it.third }, items.indexOfFirst { it.first == model.tab }) { model.tab = items[it].first } }) { space ->
        Box(Modifier.padding(space).consumeWindowInsets(space).imePadding()) {
            when (model.tab) {
                Tab.Overview -> Overview(model)
                Tab.Servers -> Servers(model)
                Tab.Own -> OwnScreen(model)
            }
        }
    }
}

@Composable
fun Bottom(items: List<Pair<ImageVector, String>>, on: Int, choose: (Int) -> Unit) = NavigationBar(containerColor = Ink.card) {
    items.forEachIndexed { i, (icon, text) ->
        NavigationBarItem(
            i == on, { choose(i) }, { Icon(icon, null) }, label = { Text(text, textAlign = TextAlign.Center) },
            colors = NavigationBarItemDefaults.colors(
                selectedIconColor = MaterialTheme.colorScheme.secondary, indicatorColor = MaterialTheme.colorScheme.primary.copy(alpha = 0.2f),
                selectedTextColor = Ink.text, unselectedIconColor = Ink.muted, unselectedTextColor = Ink.muted,
            ),
        )
    }
}
