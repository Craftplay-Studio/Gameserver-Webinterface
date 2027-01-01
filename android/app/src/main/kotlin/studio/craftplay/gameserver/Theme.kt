package studio.craftplay.gameserver

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.text.ExperimentalTextApi
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The colors and fonts of the web interface, see static/style.css.

object Ink {
    val text = Color(0xFFEEF2F0)
    val muted = Color(0xFFA3B0AE)
    val line = Color(0xFF2C3B3F)
    val bg = Color(0xFF0F181A)
    val card = Color(0xFF1A2629)
    val soft = Color(0xFF223033)
    val button = Color(0xFF2B3B3F)
    val field = Color(0xFF111C1F)
    val track = Color(0xFF304044)
    val console = Color(0xFF070D0F)
    val ok = Color(0xFF6FDB9F)
    val okBack = Color(0xFF17362A)
    val warn = Color(0xFFFFC561)
    val warnBack = Color(0xFF3A2F17)
    val bad = Color(0xFFFF9D94)
    val badBack = Color(0xFF44211F)
}

fun color(hex: String, otherwise: Color = Color(0xFFFF7A5C)): Color =
    if (Regex("#[0-9a-fA-F]{6}").matches(hex)) Color(0xFF000000 or hex.drop(1).toLong(16)) else otherwise

private fun contrast(a: Color, b: Color): Float {
    val x = a.luminance() + 0.05f
    val y = b.luminance() + 0.05f
    return maxOf(x, y) / minOf(x, y)
}

@OptIn(ExperimentalTextApi::class)
private fun family(id: Int) = FontFamily(listOf(400, 500, 600, 700, 800).map {
    Font(id, FontWeight(it), variationSettings = FontVariation.Settings(FontVariation.weight(if (id == R.font.red_hat_text) minOf(it, 700) else it)))
})

val Display = family(R.font.red_hat_display)
val Body = family(R.font.red_hat_text)

@Composable
fun AppTheme(accent: String, content: @Composable () -> Unit) {
    val main = color(accent)
    val dark = Color(0xFF0D1416)
    val on = if (contrast(main, Color.White) > contrast(main, dark)) Color.White else dark
    val scheme = darkColorScheme(
        primary = main, onPrimary = on, secondary = lerp(main, Color.White, 0.25f), onSecondary = dark,
        background = Ink.bg, onBackground = Ink.text, surface = Ink.bg, onSurface = Ink.text,
        surfaceVariant = Ink.soft, onSurfaceVariant = Ink.muted, outline = Ink.track, outlineVariant = Ink.line,
        surfaceContainer = Ink.card, surfaceContainerHigh = Ink.soft, surfaceContainerHighest = Ink.soft, surfaceContainerLow = Ink.card,
        error = Ink.bad, onError = dark,
    )
    val base = Typography()
    fun head(size: Int, weight: Int) = TextStyle(fontFamily = Display, fontWeight = FontWeight(weight), fontSize = size.sp, lineHeight = (size * 1.2).sp, letterSpacing = (-0.2).sp)
    fun text(size: Double, weight: Int = 400) = TextStyle(fontFamily = Body, fontWeight = FontWeight(weight), fontSize = size.sp, lineHeight = (size * 1.45).sp)
    MaterialTheme(
        colorScheme = scheme,
        typography = base.copy(
            headlineLarge = head(32, 800), headlineMedium = head(25, 800), headlineSmall = head(22, 800),
            titleLarge = head(20, 700), titleMedium = head(18, 700), titleSmall = text(15.0, 600),
            bodyLarge = text(16.0), bodyMedium = text(15.0), bodySmall = text(13.5),
            labelLarge = text(15.0, 600), labelMedium = text(13.0, 600), labelSmall = text(12.0, 500),
        ),
        content = content,
    )
}

/** Icons are drawn as lines, like those of the web interface. */
object Icons {
    private fun icon(vararg paths: String): ImageVector {
        val b = ImageVector.Builder(defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
        for (p in paths) {
            b.addPath(
                PathParser().parsePathString(p).toNodes(), stroke = SolidColor(Color.Black), strokeLineWidth = 2f,
                strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
            )
        }
        return b.build()
    }

    private fun circle(x: Float, y: Float, r: Float) = "M${x - r},${y}a$r,$r 0 1,0 ${2 * r},0a$r,$r 0 1,0 ${-2 * r},0"

    val servers = icon("M4,3H20a2,2 0 0 1 2,2V9a2,2 0 0 1 -2,2H4a2,2 0 0 1 -2,-2V5a2,2 0 0 1 2,-2z", "M4,13H20a2,2 0 0 1 2,2V19a2,2 0 0 1 -2,2H4a2,2 0 0 1 -2,-2V15a2,2 0 0 1 2,-2z", "M6,7h0.01M6,17h0.01")
    val person = icon(circle(12f, 8f, 4f), "M4,21c0,-4 4,-6 8,-6s8,2 8,6")
    val people = icon(circle(9f, 8f, 3.5f), "M2,20c0,-4 3,-6 7,-6s7,2 7,6M16,5a3.5,3.5 0 0 1 0,6M18,14c3,1 4,3 4,6")
    val home = icon("M3,11l9,-8 9,8v10H3z")
    val terminal = icon("M4,6l6,6 -6,6M12,18h8")
    val chart = icon("M3,3v18h18M7,15l4,-5 4,3 5,-7")
    val back = icon("M15,5l-7,7 7,7")
    val next = icon("M9,5l7,7 -7,7")
    val find = icon(circle(11f, 11f, 7f), "M16,16l5,5")
    val close = icon("M6,6l12,12M18,6L6,18")
    val send = icon("M4,12h15M13,6l6,6 -6,6")
    val lock = icon("M5,11h14v10H5zM8,11V7a4,4 0 0 1 8,0v4")
    val phone = icon("M8,2h8a2,2 0 0 1 2,2v16a2,2 0 0 1 -2,2H8a2,2 0 0 1 -2,-2V4a2,2 0 0 1 2,-2zM11,18h2")
    val check = icon("M5,12l5,5L19,7")
    val eye = icon("M2,12s4,-7 10,-7 10,7 10,7 -4,7 -10,7S2,12 2,12z", circle(12f, 12f, 3f))
    val mail = icon("M3,5h18v14H3zM3,6l9,7 9,-7")
    val file = icon("M3,6h7l2,2h9v12H3z")
    val add = icon("M12,5v14M5,12h14")
    val exit = icon("M10,4H4v16h6M15,8l4,4 -4,4M19,12H9")
}
