package studio.craftplay.gameserver

import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** Says since when the shown state is old. */
@Composable
fun Offline(model: Model, modifier: Modifier = Modifier) {
    val why = model.offline ?: return
    val at = if (model.homeAt == 0L) "" else {
        " Du siehst den Stand vom " + DateUtils.formatDateTime(LocalContext.current, model.homeAt, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME or DateUtils.FORMAT_NUMERIC_DATE) + "."
    }
    Message(why + at, modifier, false)
}

@Composable
private fun Waiting(model: Model) = Box(Modifier.fillMaxSize().padding(24.dp), Alignment.Center) {
    if (model.offline == null) CircularProgressIndicator() else Offline(model)
}

/** Start or stop and restart. Asks first if somebody is playing. */
@Composable
fun PowerButtons(model: Model, s: Server, modifier: Modifier = Modifier) {
    var sure by remember { mutableStateOf<String?>(null) }
    val busy = model.busy[s.id]
    val online = model.offline == null
    if (!s.may) return
    fun run(action: String) = if (s.players > 0) sure = action else model.power(s, action)
    Row(modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
        when {
            busy != null -> Action(busy, Modifier.weight(1f), busy = true) {}
            s.running -> {
                Action("Neu starten", Modifier.weight(1f), enabled = online) { run("restart") }
                Action("Stoppen", Modifier.weight(1f), Kind.Danger, enabled = online) { run("stop") }
            }
            s.startable -> Action("Starten", Modifier.weight(1f), Kind.Main, enabled = online) { model.power(s, "start") }
        }
    }
    sure?.let { action ->
        val who = if (s.players == 1) "1 Spieler ist" else "${s.players} Spieler sind"
        Ask(if (action == "stop") "${s.name} stoppen?" else "${s.name} neu starten?", "$who gerade auf dem Server.", if (action == "stop") "Stoppen" else "Neu starten", no = { sure = null }) { model.power(s, action) }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ServerCard(model: Model, s: Server, chosen: Boolean, choosing: Boolean, choose: () -> Unit) = Column(
    Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Ink.card).outlined(chosen, MaterialTheme.colorScheme.primary)
        .combinedClickable(role = Role.Button, onLongClickLabel = "Auswählen", onLongClick = choose) { if (choosing) choose() else model.server = s.id }
        .semantics { selected = chosen },
) {
    Cover(model, s, false, Modifier.fillMaxWidth().aspectRatio(616f / 300f)) { Badge(s.state, s.look, Modifier.padding(12.dp)) }
    Column(Modifier.padding(16.dp, 13.dp, 16.dp, 16.dp)) {
        Text(s.name, style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Hint(listOf(s.game, s.owner).filter { it.isNotEmpty() }.joinToString(" · "))
        Row(Modifier.fillMaxWidth().padding(top = 10.dp, bottom = 8.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
            Text(s.left, Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Hint(s.right)
        }
        Bar(s.percent)
        if (!choosing && s.may && (s.running || s.startable || model.busy[s.id] != null)) PowerButtons(model, s, Modifier.padding(top = 14.dp))
    }
}

@Composable
fun Servers(model: Model) {
    val home = model.home ?: return Waiting(model)
    var search by rememberSaveable { mutableStateOf("") }
    var searching by rememberSaveable { mutableStateOf(false) }
    val chosen = remember { mutableStateListOf<Long>() }
    chosen.removeAll { id -> home.servers.none { it.id == id } }
    BackHandler(searching || chosen.isNotEmpty()) {
        if (chosen.isNotEmpty()) chosen.clear() else {
            searching = false
            search = ""
        }
    }
    val list = home.servers.filter { s -> listOf(s.name, s.game, s.owner, s.slave, s.address, s.id.toString()).any { it.contains(search.trim(), true) } }
    Column(Modifier.fillMaxSize().statusTop()) {
        if (chosen.isEmpty()) {
            Top(if (home.role == "admin") "Server" else "Meine Server", home.headline) {
                IconButton({
                    searching = !searching
                    search = ""
                }) { Icon(if (searching) Icons.close else Icons.find, if (searching) "Suche schließen" else "Suchen") }
            }
        } else {
            Top("${chosen.size} ausgewählt") { IconButton({ chosen.clear() }) { Icon(Icons.close, "Auswahl aufheben") } }
        }
        if (searching) Field("Name, Spiel oder Adresse", search, Modifier.padding(16.dp, 0.dp, 16.dp, 10.dp), last = true) { search = it }
        LazyVerticalGrid(
            GridCells.Adaptive(300.dp), Modifier.weight(1f), contentPadding = PaddingValues(16.dp, 2.dp, 16.dp, 20.dp),
            horizontalArrangement = Arrangement.spacedBy(14.dp), verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (model.offline != null) item(span = { GridItemSpan(maxLineSpan) }) { Offline(model) }
            if (list.isEmpty()) item(span = { GridItemSpan(maxLineSpan) }) {
                Panel { Text(if (search.isNotBlank()) "Kein Server passt zu „${search.trim()}“." else "Hier erscheinen deine Gameserver, sobald dir ein Administrator einen zuweist.") }
            }
            items(list, { it.id }) { s ->
                ServerCard(model, s, s.id in chosen, chosen.isNotEmpty()) { if (!chosen.remove(s.id)) chosen.add(s.id) }
            }
        }
        if (chosen.isNotEmpty()) BulkBar(model, home.servers.filter { it.id in chosen }) { chosen.clear() }
    }
}

@Composable
private fun BulkBar(model: Model, list: List<Server>, done: () -> Unit) {
    var sure by remember { mutableStateOf<String?>(null) }
    val players = list.sumOf { it.players }
    fun run(action: String) {
        model.powerAll(list.map { it.id }, action)
        done()
    }
    fun start(action: String) = if (players > 0 && action != "start") sure = action else run(action)
    Row(Modifier.fillMaxWidth().background(Ink.card).padding(12.dp), Arrangement.spacedBy(8.dp)) {
        val online = model.offline == null
        Action("Starten", Modifier.weight(1f), enabled = online && list.any { it.may && it.startable }) { start("start") }
        Action("Neustart", Modifier.weight(1f), enabled = online && list.any { it.may && it.running }) { start("restart") }
        Action("Stoppen", Modifier.weight(1f), Kind.Danger, enabled = online && list.any { it.may && it.running }) { start("stop") }
    }
    sure?.let { action ->
        Ask(if (action == "stop") "Ausgewählte Server stoppen?" else "Ausgewählte Server neu starten?", "Dort sind gerade $players Spieler online.", if (action == "stop") "Stoppen" else "Neu starten", no = { sure = null }) { run(action) }
    }
}

// --- administrators ---

@Composable
fun Overview(model: Model) {
    val home = model.home ?: return Waiting(model)
    val troubled = home.servers.filter { it.kind == "error" || it.kind == "missing" || it.kind == "away" }
    Column(Modifier.fillMaxSize().statusTop().verticalScroll(rememberScrollState())) {
        Top("Übersicht", home.headline)
        Column(Modifier.padding(16.dp, 2.dp, 16.dp, 20.dp), Arrangement.spacedBy(14.dp)) {
            Offline(model)
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
                Value("Läuft", home.servers.count { it.running }.toString(), Modifier.weight(1f))
                Value("Gestoppt", home.servers.count { it.kind == "stopped" }.toString(), Modifier.weight(1f))
                Value("Spieler", home.servers.sumOf { it.players }.toString(), Modifier.weight(1f))
            }
            if (troubled.isNotEmpty()) {
                Heading("Braucht Aufmerksamkeit")
                troubled.forEach { Entry(Icons.servers, it.name, "${it.game}, ${it.state}", tint = Ink.bad) { model.server = it.id } }
            }
            Heading("Slaves")
            if (home.slaves.isEmpty()) Panel { Text("Noch kein Slave verbunden.") }
            home.slaves.forEach { SlavePanel(it) }
        }
    }
}

@Composable
private fun SlavePanel(slave: Slave) = Panel {
    Row(Modifier.fillMaxWidth(), Arrangement.SpaceBetween, Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(slave.name, style = MaterialTheme.typography.titleMedium)
            Hint(slave.host)
        }
        Badge(if (slave.up) "Verbunden" else "Nicht erreichbar", if (slave.up) "ok" else "bad")
    }
    slave.load.forEach {
        Column(Modifier.padding(top = 12.dp)) {
            Text(it.label, style = MaterialTheme.typography.titleSmall)
            Hint(it.text, color = if (it.hot) Ink.bad else Ink.muted)
            Bar(it.percent, Modifier.padding(top = 6.dp), it.hot)
        }
    }
}

@Composable
fun Value(label: String, value: String, modifier: Modifier = Modifier) = Column(modifier.clip(RoundedCornerShape(14.dp)).background(Ink.card).padding(13.dp, 11.dp)) {
    Hint(label)
    Text(value, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
}
