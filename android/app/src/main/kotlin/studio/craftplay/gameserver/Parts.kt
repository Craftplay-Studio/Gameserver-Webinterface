package studio.craftplay.gameserver

import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

/** Repeats [work] while the screen is visible. */
@Composable
fun Every(millis: Long, vararg keys: Any?, work: suspend () -> Unit) {
    val owner = LocalLifecycleOwner.current
    LaunchedEffect(millis, *keys) {
        owner.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                work()
                delay(millis)
            }
        }
    }
}

@Composable
fun Panel(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) =
    Column(modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Ink.card).padding(16.dp), content = content)

@Composable
fun Heading(text: String, modifier: Modifier = Modifier) =
    Text(text, modifier.semantics { heading() }, style = MaterialTheme.typography.titleLarge)

@Composable
fun Hint(text: String, modifier: Modifier = Modifier, color: Color = Ink.muted) =
    Text(text, modifier, color = color, style = MaterialTheme.typography.bodySmall)

/** The title at the top of a page. */
@Composable
fun Top(title: String, sub: String = "", back: (() -> Unit)? = null, actions: @Composable RowScope.() -> Unit = {}) =
    Row(Modifier.fillMaxWidth().padding(start = if (back == null) 20.dp else 6.dp, end = 8.dp, top = 10.dp, bottom = 10.dp).heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
        if (back != null) IconButton(back) { Icon(Icons.back, "Zurück") }
        Column(Modifier.weight(1f)) {
            Text(title, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (sub.isNotEmpty()) Hint(sub)
        }
        actions()
    }

/** The state of a server. [look] is "ok", "w", "bad" or "", as in the web interface. */
@Composable
fun Badge(text: String, look: String, modifier: Modifier = Modifier) {
    val (front, back) = when (look) {
        "ok" -> Ink.ok to Ink.okBack
        "w" -> Ink.warn to Ink.warnBack
        "bad" -> Ink.bad to Ink.badBack
        else -> Ink.text to Ink.soft
    }
    Text(text, modifier.clip(RoundedCornerShape(20.dp)).background(back).padding(horizontal = 11.dp, vertical = 4.dp), color = front, style = MaterialTheme.typography.labelMedium)
}

@Composable
fun Bar(percent: Int, modifier: Modifier = Modifier, hot: Boolean = false) =
    Box(modifier.fillMaxWidth().height(5.dp).clip(RoundedCornerShape(5.dp)).background(Ink.track)) {
        Box(Modifier.fillMaxHeight().fillMaxWidth(percent.coerceIn(0, 100) / 100f).background(if (hot) Ink.bad else MaterialTheme.colorScheme.primary))
    }

enum class Kind { Main, Plain, Danger }

@Composable
fun Action(text: String, modifier: Modifier = Modifier, kind: Kind = Kind.Plain, enabled: Boolean = true, busy: Boolean = false, onClick: () -> Unit) {
    val colors = when (kind) {
        Kind.Main -> ButtonDefaults.buttonColors()
        Kind.Plain -> ButtonDefaults.buttonColors(Ink.button, Ink.text)
        Kind.Danger -> ButtonDefaults.buttonColors(Ink.button, Ink.bad)
    }
    Button(onClick, modifier.heightIn(min = 48.dp), enabled && !busy, RoundedCornerShape(12.dp), colors) {
        if (busy) CircularProgressIndicator(Modifier.padding(end = 10.dp).size(18.dp), strokeWidth = 2.dp, color = Ink.muted)
        Text(text, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.labelLarge)
    }
}

@Composable
fun Field(
    label: String, value: String, modifier: Modifier = Modifier, hint: String = "", placeholder: String = "", secret: Boolean = false, type: KeyboardType = KeyboardType.Text,
    last: Boolean = false, enabled: Boolean = true, mono: Boolean = false, onDone: () -> Unit = {}, trailing: (@Composable () -> Unit)? = null, onChange: (String) -> Unit,
) = Column(modifier.fillMaxWidth(), Arrangement.spacedBy(6.dp)) {
    var show by rememberSaveable { mutableStateOf(false) }
    OutlinedTextField(
        value, onChange, Modifier.fillMaxWidth(), enabled = enabled, singleLine = true, label = { Text(label) },
        placeholder = if (placeholder.isEmpty()) null else ({ Text(placeholder, color = Ink.muted) }),
        textStyle = MaterialTheme.typography.bodyLarge.let { if (mono) it.copy(fontFamily = FontFamily.Monospace) else it },
        shape = RoundedCornerShape(12.dp),
        visualTransformation = if (secret && !show) PasswordVisualTransformation() else VisualTransformation.None,
        keyboardOptions = KeyboardOptions(
            KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = if (secret) KeyboardType.Password else type,
            imeAction = if (last) ImeAction.Done else ImeAction.Next,
        ),
        keyboardActions = KeyboardActions(onDone = { onDone() }),
        trailingIcon = trailing ?: if (secret) ({
            IconButton({ show = !show }) { Icon(Icons.eye, if (show) "Passwort verbergen" else "Passwort zeigen", tint = if (show) MaterialTheme.colorScheme.primary else Ink.muted) }
        }) else null,
        colors = OutlinedTextFieldDefaults.colors(
            unfocusedContainerColor = Ink.field, focusedContainerColor = Ink.field, disabledContainerColor = Ink.field, unfocusedBorderColor = Ink.line, unfocusedLabelColor = Ink.muted,
        ),
    )
    if (hint.isNotEmpty()) Hint(hint)
}

@Composable
fun Message(text: String, modifier: Modifier = Modifier, bad: Boolean = true) =
    Text(
        text, modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(if (bad) Ink.badBack else Ink.warnBack).padding(14.dp, 11.dp),
        color = if (bad) Ink.bad else Ink.warn, style = MaterialTheme.typography.bodyMedium,
    )

@Composable
fun Entry(icon: ImageVector, title: String, sub: String = "", tint: Color = MaterialTheme.colorScheme.primary, onClick: (() -> Unit)?) =
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Ink.card).then(if (onClick == null) Modifier else Modifier.clickable(onClick = onClick)).padding(16.dp, 13.dp),
        Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
    ) {
        Icon(icon, null, tint = tint)
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleSmall)
            if (sub.isNotEmpty()) Hint(sub)
        }
        if (onClick != null) Icon(Icons.next, null, Modifier.size(18.dp), tint = Ink.muted)
    }

@Composable
fun Ask(title: String, text: String, yes: String, danger: Boolean = true, no: () -> Unit, onYes: () -> Unit) = AlertDialog(
    onDismissRequest = no, title = { Text(title, style = MaterialTheme.typography.titleLarge) }, text = { Text(text) },
    confirmButton = { TextButton({ no(); onYes() }) { Text(yes, color = if (danger) Ink.bad else MaterialTheme.colorScheme.primary) } },
    dismissButton = { TextButton(no) { Text("Abbrechen", color = Ink.text) } }, containerColor = Ink.soft,
)

// --- pictures ---

private val pictures = object : LruCache<String, ImageBitmap>(48 shl 20) {
    override fun sizeOf(key: String, value: ImageBitmap) = value.width * value.height * 4
}

@Composable
fun picture(model: Model, path: String): ImageBitmap? {
    val account = model.current
    val key = account?.url + path
    return produceState(if (path.isEmpty()) null else pictures.get(key), key) {
        if (value != null || path.isEmpty() || account == null) return@produceState
        repeat(3) { attempt ->
            val bytes = try {
                model.api(account).picture(path)
            } catch (_: ApiError) {
                null
            } catch (_: UnknownCertificate) {
                null
            }
            val image = bytes?.let { withContext(Dispatchers.Default) { decode(it) } }
            if (image != null) {
                pictures.put(key, image)
                value = image
                return@produceState
            }
            delay(3_000L * (attempt + 1)) // the master may still be loading it
        }
    }.value
}

private fun decode(bytes: ByteArray): ImageBitmap? {
    val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size, size)
    val options = BitmapFactory.Options().apply { inSampleSize = maxOf(1, size.outWidth / 1400) }
    return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)?.asImageBitmap()
}

/** The picture of a game, or its name on its color. */
@Composable
fun Cover(model: Model, server: Server, wide: Boolean, modifier: Modifier = Modifier, content: @Composable BoxScope.() -> Unit = {}) = Box(modifier.background(color(server.color, Ink.track))) {
    val image = picture(model, if (wide) server.hero else server.card)
    val named = !wide && (image == null || server.cover.isNotEmpty())
    val dark = if (named && image != null) 0.55f else 1f
    val off = !wide && !server.running
    if (image != null) {
        val matrix = ColorMatrix().apply {
            if (off) setToSaturation(0.15f)
            val scale = dark * if (off) 0.75f else 1f
            timesAssign(ColorMatrix().apply { setToScale(scale, scale, scale, 1f) })
        }
        Image(image, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop, colorFilter = ColorFilter.colorMatrix(matrix))
    } else {
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Color(0x24FFFFFF), Color(0x66000000)))))
    }
    if (named) Text(server.game, Modifier.align(Alignment.Center).padding(18.dp), color = Color.White, textAlign = TextAlign.Center, style = MaterialTheme.typography.headlineSmall)
    content()
}

@Composable
fun Logo(model: Model?, brand: Brand, size: Int) {
    val own = if (model != null && brand.logo.isNotEmpty()) picture(model, brand.logo) else null
    if (own != null) Image(own, brand.name, Modifier.height(size.dp)) else Icon(Icons.servers, null, Modifier.size(size.dp), tint = MaterialTheme.colorScheme.primary)
}

fun Modifier.outlined(on: Boolean, color: Color) = if (on) border(2.dp, color, RoundedCornerShape(16.dp)) else this

/** Keeps a page below the clock of the phone. */
fun Modifier.statusTop() = statusBarsPadding()
