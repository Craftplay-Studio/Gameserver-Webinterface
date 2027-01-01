package studio.craftplay.gameserver

import android.app.Application
import android.graphics.Bitmap
import android.graphics.Canvas
import android.view.View
import androidx.compose.ui.test.ComposeTimeoutException
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelProvider
import java.io.File
import java.nio.ByteBuffer
import java.time.Duration
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import org.junit.After
import org.junit.Assume.assumeTrue
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowSystemClock

/**
 * Uses the whole app against a running master with the address GSW_LIVE, as somebody would by hand.
 * Without GSW_LIVE it is skipped. Pictures of the screens go to GSW_SHOTS.
 */
@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w384dp-h832dp-port-xxhdpi")
class LiveTest {
    companion object {
        private val address = System.getenv("GSW_LIVE").orEmpty()

        @JvmStatic
        @BeforeClass
        fun prepare() {
            assumeTrue(address.isNotEmpty())
            Model.safe = { object : Safe {
                override fun seal(plain: ByteArray) = plain.reversedArray()
                override fun open(sealed: ByteArray) = sealed.reversedArray()
            } }
        }
    }

    @get:Rule
    val rule = createAndroidComposeRule<MainActivity>()

    /** In the application of the model. That is the one of the first test, because the factory of the models keeps it. */
    @After
    fun forget() {
        val app = ViewModelProvider(rule.activity)[Model::class.java].getApplication<Application>()
        app.getSharedPreferences("accounts", 0).edit().clear().commit()
    }

    /** Draws all windows, because captureToImage does not work without a real screen. */
    private fun shot(name: String) {
        val dir = System.getenv("GSW_SHOTS") ?: return
        Thread.sleep(300)
        rule.mainClock.advanceTimeBy(6_000) // messages go away
        rule.waitForIdle()
        rule.runOnUiThread {
            val global = Class.forName("android.view.WindowManagerGlobal")
            val all = global.getMethod("getInstance").invoke(null)
            val names = global.getMethod("getViewRootNames").invoke(all) as Array<*>
            val views = names.map { global.getMethod("getRootView", String::class.java).invoke(all, it) as View }
            val image = Bitmap.createBitmap(views[0].width, views[0].height, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(image)
            views.forEachIndexed { i, v ->
                if (i > 0) {
                    canvas.drawColor(0x99000000.toInt())
                    canvas.translate((image.width - v.width) / 2f, (image.height - v.height) / 2f)
                }
                v.draw(canvas)
            }
            File(dir, "$name.png").outputStream().use { image.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }

    private fun there(text: String) = try {
        rule.waitUntil("„$text“", 12_000) { rule.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty() }
    } catch (e: ComposeTimeoutException) {
        shot("fehler")
        throw e
    }

    private fun button(text: String): SemanticsNodeInteraction {
        rule.waitUntil("Schaltfläche „$text“", 20_000) { rule.onAllNodes(hasText(text, substring = true) and hasClickAction()).fetchSemanticsNodes().isNotEmpty() }
        return rule.onAllNodes(hasText(text, substring = true) and hasClickAction()).onLast()
    }

    private fun tap(text: String) {
        val b = button(text)
        reveal(b)
        b.performClick()
    }

    private fun reveal(node: SemanticsNodeInteraction) {
        try {
            node.performScrollTo()
        } catch (_: AssertionError) {
            // not in something that scrolls
        }
    }

    private fun type(field: String, text: String) = rule.onNode(hasText(field, substring = true) and hasSetTextAction()).let {
        reveal(it)
        it.performTextClearance()
        it.performTextInput(text)
    }

    private fun login(name: String, password: String, code: String = "") {
        there("Adresse")
        type("Adresse", address)
        type("Benutzername", name)
        there("Unbekanntes Zertifikat")
        if (name == "lena") shot("zertifikat")
        tap("Diesem Zertifikat vertrauen")
        there("Verbindung ist sicher")
        type("Passwort", password)
        if (code.isNotEmpty()) type("Code aus", code)
        tap("Anmelden")
    }

    private fun totp(): String {
        var bits = ""
        for (c in "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP") bits += "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567".indexOf(c).toString(2).padStart(5, '0')
        val key = bits.chunked(8).map { it.toInt(2).toByte() }.toByteArray()
        val sum = Mac.getInstance("HmacSHA1").apply { init(SecretKeySpec(key, "HmacSHA1")) }.doFinal(ByteBuffer.allocate(8).putLong(System.currentTimeMillis() / 30_000).array())
        val n = ByteBuffer.wrap(sum, sum.last().toInt() and 15, 4).int and 0x7fffffff
        return "%06d".format(n % 1_000_000)
    }

    @Test
    fun user() {
        shot("anmeldung")
        login("lena", "falsch")
        there("Anmeldung fehlgeschlagen")
        shot("falsch")
        type("Passwort", "correct-horse-1")
        tap("Anmelden")
        there("Meine Server")
        there("Midgard")
        Thread.sleep(4000) // the pictures
        shot("server")
        rule.onNode(hasScrollToNodeAction()).performScrollToNode(hasText("Werkstatt", substring = true))
        tap("Werkstatt")
        there("Noch keine Ausgabe")
        tap("Starten")
        there("Der Server wurde gestartet.")
        there("ARGS=")
        there("Befehl an den Server")
        type("Befehl an den Server", "hallo welt")
        rule.onNode(hasContentDescription("Senden")).performClick()
        there("CMD=hallo welt")
        shot("konsole")
        rule.onNode(hasContentDescription("Zurück")).performClick()
        rule.onNode(hasScrollToNodeAction()).performScrollToNode(hasText("Midgard", substring = true))
        tap("Midgard")
        tap("Spieler")
        there("Mia")
        shot("spieler")
        tap("Bannen")
        rule.waitUntil(5_000) { rule.onAllNodes(isDialog()).fetchSemanticsNodes().isNotEmpty() }
        shot("bannen")
        tap("Abbrechen")
        tap("Auslastung")
        there("Arbeitsspeicher")
        Thread.sleep(1500)
        shot("auslastung")
        tap("Konsole")
        tap("Starten")
        there("Der Server wurde gestartet.")
        there("ARGS=")
        tap("Stoppen")
        there("Der Server wurde gestoppt.")
        rule.onNode(hasContentDescription("Zurück")).performClick()
        tap("Konto")
        there("Nur dieses")
        shot("konto")
        tap("E-Mail-Adresse")
        there("Passwort zur Bestätigung")
        shot("email")
        rule.onNode(hasContentDescription("Zurück")).performClick()
        tap("Authentifikator")
        tap("Authentifikator einrichten")
        there("Schlüssel")
        shot("authentifikator")
        rule.onNode(hasContentDescription("Zurück")).performClick()
        tap("Abmelden")
        shot("abmelden")
        rule.onAllNodes(hasText("Abmelden") and hasClickAction()).onLast().performClick()
        there("Mit deinem Webinterface verbinden")
    }

    @Test
    fun admin() {
        login("chef", "correct-horse-1", totp())
        there("Node 1")
        there("Festplatte")
        shot("admin")
        tap("Server")
        there("Midgard")
        tap("Midgard")
        there("Installation")
        tap("Installation")
        there("Success!")
        shot("installation")
        // Away for more than a minute, so the app is locked.
        rule.activityRule.scenario.moveToState(Lifecycle.State.CREATED)
        ShadowSystemClock.advanceBy(Duration.ofSeconds(61))
        rule.activityRule.scenario.moveToState(Lifecycle.State.RESUMED)
        there("Gesperrt")
        shot("gesperrt")
    }

    @Test
    fun startPassword() {
        login("neu", "start-password-1")
        there("Eigenes Passwort")
        shot("startpasswort")
        type("Bisheriges Passwort", "start-password-1")
        type("Neues Passwort wiederholen", "my-own-password")
        rule.onNode(hasText("Neues Passwort") and hasSetTextAction()).performTextInput("my-own-password")
        tap("Passwort ändern")
        there("Hier erscheinen deine Gameserver")
        shot("leer")
    }
}
