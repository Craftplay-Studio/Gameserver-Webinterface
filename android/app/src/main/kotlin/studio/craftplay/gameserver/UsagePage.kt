package studio.craftplay.gameserver

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.log10
import kotlin.math.pow

private fun number(v: Double, digits: Int) = String.format(Locale.GERMANY, "%,.${digits}f", v)

private fun clock(t: Long, day: Boolean) = SimpleDateFormat(if (day) "dd.MM. HH:mm" else "HH:mm", Locale.GERMANY).format(Date(t * 1000))

@Composable
fun UsagePage(model: Model, s: Server, d: Detail?) {
    var hours by rememberSaveable { mutableIntStateOf(1) }
    var usage by remember(s.id, hours) { mutableStateOf<Usage?>(null) }
    Every(60_000, s.id, hours) { model.ask { Usage(it.get("server/${s.id}/usage?hours=$hours")) }?.let { usage = it } }
    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
        listOf(1 to "1 Std.", 6 to "6 Std.", 24 to "24 Std.", 168 to "7 Tage").forEach { (h, text) -> Chip(text, h == hours, Modifier.weight(1f)) { hours = h } }
    }
    val u = usage
    if (u == null) {
        if (model.offline == null) Box(Modifier.fillMaxWidth().padding(40.dp), Alignment.Center) { CircularProgressIndicator() }
    } else {
        Chart("Prozessor", "100 % sind ein ganzer Kern", u, hours, 0.0, u.maxCpu.toDouble(), { it.cpu.toDouble() }) { number(it, 0) + " %" }
        Chart("Arbeitsspeicher", "In GB, ohne den Zwischenspeicher von Linux", u, hours, (d?.ramMB ?: 0) / 1024.0, u.maxMem / 1024.0, { it.mem / 1024.0 }) { number(it, 1) + " GB" }
        Hint("Der Slave misst einmal pro Minute und behält sieben Tage. Längere Zeiträume zeigen Mittelwerte, die Spitze ist der höchste Wert einer einzelnen Minute.")
    }
    if (d != null) Panel {
        Text("Zugewiesen", style = MaterialTheme.typography.titleMedium)
        Hint("Arbeitsspeicher: höchstens ${number(d.ramMB / 1024.0, if (d.ramMB % 1024 == 0) 0 else 1)} GB", Modifier.padding(top = 6.dp))
        Hint("Prozessor: " + if (d.cores > 0) "${d.cores} Kerne, geteilt" else "alle Kerne, geteilt")
        if (d.slots > 0) Hint("Slots: ${d.slots}")
    }
    if (d != null && d.plans.isNotEmpty()) Panel {
        Text("Zeitplan", Modifier.padding(bottom = 6.dp), style = MaterialTheme.typography.titleMedium)
        d.plans.forEach { Hint(it) }
    }
}

/** One measure over time, as on the page "Auslastung" of the web interface. */
@Composable
private fun Chart(title: String, sub: String, usage: Usage, hours: Int, limit: Double, peak: Double, get: (Sample) -> Double, text: (Double) -> String) = Panel {
    val list = usage.samples
    var at by remember(list) { mutableIntStateOf(-1) }
    Text(title, style = MaterialTheme.typography.titleMedium)
    Hint(sub)
    if (list.isEmpty()) {
        Text("In diesem Zeitraum lief der Server nicht oder es wurde noch nichts gemessen.", Modifier.padding(top = 12.dp))
        return@Panel
    }
    Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), Arrangement.SpaceBetween) {
        val touched = list.getOrNull(at)
        listOf(
            (if (touched == null) "Zuletzt" else clock(touched.time, hours > 12)) to get(touched ?: list.last()),
            "Mittel" to list.sumOf(get) / list.size, "Spitze" to peak,
        ).forEach { (k, v) ->
            Column {
                Hint(k)
                Text(text(v), style = MaterialTheme.typography.titleSmall)
            }
        }
    }
    val high = maxOf(limit, if (limit == 0.0) 100.0 else 0.4, list.maxOf(get))
    val p = 10.0.pow(floor(log10(high / 4)))
    val step = listOf(1.0, 2.0, 2.5, 5.0, 10.0).map { it * p }.first { it >= high / 4 }
    val max = (ceil(high / step - 1e-9) * step).let { if (limit > 0 && it < limit * 1.08) it + step else it }
    val now = System.currentTimeMillis() / 1000.0
    val from = now - hours * 3600
    val main = MaterialTheme.colorScheme.primary
    val measure = rememberTextMeasurer()
    val small = MaterialTheme.typography.labelSmall.copy(color = Ink.muted, fontSize = 11.sp)
    Canvas(
        Modifier.fillMaxWidth().height(190.dp)
            .semantics { contentDescription = "$title, zuletzt ${text(get(list.last()))}, Spitze ${text(peak)}" }
            .pointerInput(list) {
                fun pick(x: Float) {
                    val left = 40.dp.toPx()
                    val t = from + (x - left) / (size.width - left - 8.dp.toPx()) * (now - from)
                    at = list.indices.minBy { abs(list[it].time - t) }
                }
                awaitEachGesture {
                    val down = awaitFirstDown()
                    pick(down.position.x)
                    horizontalDrag(down.id) {
                        pick(it.position.x)
                        it.consume()
                    }
                    at = -1
                }
            },
    ) {
        val left = 40.dp.toPx()
        val right = size.width - 8.dp.toPx()
        val bottom = size.height - 22.dp.toPx()
        val top = 8.dp.toPx()
        fun x(t: Double) = (left + (maxOf(t, from) - from) / (now - from) * (right - left)).toFloat()
        fun y(v: Double) = (bottom - v / max * (bottom - top)).toFloat()
        for (i in 0..(max / step + 1e-9).toInt()) {
            val v = i * step
            drawLine(Ink.line, Offset(left, y(v)), Offset(right, y(v)), 1.dp.toPx())
            val m = measure.measure(number(v, if (step % 1.0 == 0.0) 0 else 1), small)
            drawText(m, topLeft = Offset(left - 6.dp.toPx() - m.size.width, y(v) - m.size.height / 2))
        }
        // Times on round hours or minutes, in the time zone of the phone.
        val zone = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 1000
        val gap = listOf(600, 1200, 3600, 7200, 14400, 21600, 86400, 172800).firstOrNull { hours * 3600.0 / it * 52.dp.toPx() <= right - left } ?: 172800
        var t = ceil((from + zone) / gap) * gap - zone
        while (t < now) {
            val m = measure.measure(SimpleDateFormat(if (gap >= 86400) "dd.MM." else "HH:mm", Locale.GERMANY).format(Date((t * 1000).toLong())), small)
            val px = x(t) - m.size.width / 2
            if (px >= left - 4.dp.toPx() && px + m.size.width <= size.width) drawText(m, topLeft = Offset(px, size.height - m.size.height))
            t += gap
        }
        // A pause in the samples is a pause in the line.
        val runs = mutableListOf<MutableList<Sample>>()
        list.forEachIndexed { i, s ->
            if (i == 0 || s.time - list[i - 1].time > usage.step * 2.5) runs.add(mutableListOf())
            runs.last().add(s)
        }
        for (run in runs) {
            if (run.size == 1) {
                drawCircle(main, 4.dp.toPx(), Offset(x(run[0].time.toDouble()), y(get(run[0]))))
                continue
            }
            val line = Path()
            run.forEachIndexed { i, s -> x(s.time.toDouble()).let { if (i == 0) line.moveTo(it, y(get(s))) else line.lineTo(it, y(get(s))) } }
            val area = Path().apply {
                addPath(line)
                lineTo(x(run.last().time.toDouble()), y(0.0))
                lineTo(x(run.first().time.toDouble()), y(0.0))
                close()
            }
            drawPath(area, main.copy(alpha = 0.14f))
            drawPath(line, main, style = Stroke(2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
        }
        if (limit > 0) {
            drawLine(Ink.muted, Offset(left, y(limit)), Offset(right, y(limit)), 1.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(5.dp.toPx(), 4.dp.toPx())))
            val m = measure.measure("Grenze " + number(limit, if (limit % 1.0 == 0.0) 0 else 1) + " GB", small)
            drawText(m, topLeft = Offset(right - m.size.width, y(limit) - m.size.height - 2.dp.toPx()))
        }
        list.getOrNull(at)?.let { s ->
            val px = x(s.time.toDouble())
            drawLine(Ink.muted, Offset(px, top), Offset(px, bottom), 1.dp.toPx())
            drawCircle(Ink.card, 7.dp.toPx(), Offset(px, y(get(s))))
            drawCircle(main, 5.dp.toPx(), Offset(px, y(get(s))))
        }
    }
}
