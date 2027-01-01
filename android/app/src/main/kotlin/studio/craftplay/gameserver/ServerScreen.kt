package studio.craftplay.gameserver

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

@Composable
fun ServerScreen(model: Model, id: Long) {
    var detail by remember(id) { mutableStateOf<Detail?>(null) }
    var page by rememberSaveable(id) { mutableIntStateOf(0) }
    val busy = model.busy[id]
    Every(4_000, id, busy == null) { model.ask { Detail(it.get("server/$id")) }?.let { detail = it } }
    val d = detail
    // The list knows the server already, so the picture is there at once.
    val s = d?.server ?: model.home?.servers?.find { it.id == id }
    val pages = buildList {
        add(Icons.terminal to "Konsole")
        if (d != null && "players" in d.pages) add(Icons.people to "Spieler")
        add(Icons.chart to "Auslastung")
    }
    val on = pages.getOrElse(page) { pages[0] }.second
    Scaffold(containerColor = Ink.bg, bottomBar = { Bottom(pages, pages.indexOfFirst { it.second == on }) { page = it } }) { space ->
        Column(Modifier.padding(bottom = space.calculateBottomPadding()).consumeWindowInsets(space).imePadding().fillMaxSize()) {
            if (s == null) {
                Top("Server $id", back = { model.server = null })
                Box(Modifier.fillMaxSize().padding(24.dp), Alignment.Center) { if (model.offline == null) CircularProgressIndicator() else Offline(model) }
                return@Column
            }
            when (on) {
                "Konsole" -> ConsolePage(model, s, d)
                "Spieler" -> Framed(model, s) { PlayersPage(model, s) }
                else -> Framed(model, s) { UsagePage(model, s, d) }
            }
        }
    }
}

@Composable
private fun Hero(model: Model, s: Server, tall: Boolean) = Cover(model, s, true, Modifier.fillMaxWidth().height(if (tall) 210.dp else 128.dp)) {
    Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Color(0x8C0B1315), 0.35f to Color(0x330B1315), 1f to Ink.bg)))
    Box(Modifier.statusBarsPadding().padding(6.dp).clip(CircleShape).background(Color(0x66000000))) {
        IconButton({ model.server = null }) { Icon(Icons.back, "Zurück", tint = Color.White) }
    }
    Column(Modifier.align(Alignment.BottomStart).padding(18.dp, 0.dp, 18.dp, 8.dp)) {
        if (tall) Badge(model.busy[s.id] ?: s.state, if (model.busy[s.id] != null) "w" else s.look, Modifier.padding(bottom = 6.dp))
        Text(s.name, color = Color.White, style = MaterialTheme.typography.headlineMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
        SelectionContainer { Hint("${s.game} · ${s.address} · ID ${s.id}", color = Color(0xFFDBE3E1)) }
    }
}

/** A page of a server that scrolls as a whole. */
@Composable
private fun Framed(model: Model, s: Server, content: @Composable () -> Unit) = Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
    Hero(model, s, false)
    Column(Modifier.padding(16.dp, 8.dp, 16.dp, 20.dp), Arrangement.spacedBy(14.dp)) {
        Offline(model)
        content()
    }
}

// --- console ---

private val consoleText = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 12.5.sp, lineHeight = 18.sp, color = Ink.text)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ConsolePage(model: Model, s: Server, d: Detail?) {
    var lines by remember(s.id) { mutableStateOf<List<String>?>(null) }
    var install by rememberSaveable(s.id) { mutableStateOf(false) }
    var kind by remember(s.id) { mutableStateOf("server") }
    var line by rememberSaveable(s.id) { mutableStateOf("") }
    val list = rememberLazyListState()
    suspend fun load() {
        model.ask { api ->
            val j = api.get("server/${s.id}/log" + if (install) "?kind=install" else "")
            kind = j.getString("kind")
            lines = j.optJSONArray("lines").texts()
        }
    }
    if (d?.console == true) Every(2_000, s.id, install) { load() }

    // Stays at the newest line, unless somebody scrolled up to read.
    var follow by remember(s.id) { mutableStateOf(true) }
    LaunchedEffect(list.isScrollInProgress) { if (!list.isScrollInProgress && lines != null) follow = !list.canScrollForward }
    LaunchedEffect(lines, install) { if (follow && !lines.isNullOrEmpty()) list.scrollToItem(lines!!.size - 1) }

    // The keyboard takes half of the screen, so then only the output and the field stay.
    val typing = WindowInsets.isImeVisible
    Column(Modifier.fillMaxSize()) {
        if (!typing) Hero(model, s, true)
        Column((if (typing) Modifier.statusBarsPadding() else Modifier).weight(1f).padding(16.dp, 8.dp, 16.dp, 12.dp), Arrangement.spacedBy(10.dp)) {
            if (!typing) {
                Offline(model)
                if (s.message.isNotEmpty()) Message(s.message, bad = s.kind == "error")
                PowerButtons(model, s)
                Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
                    Value("Spieler", s.count, Modifier.weight(1f))
                    Value("Prozessor", s.cpu, Modifier.weight(1f))
                    Value("RAM", s.mem.substringBefore(" von "), Modifier.weight(1f))
                }
                if (d?.install == true) Row(Modifier, Arrangement.spacedBy(8.dp)) {
                    Chip("Serverausgabe", kind == "server") { install = false }
                    Chip("Installation", kind == "install") { install = true }
                }
            }
            Box(Modifier.weight(1f).fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Ink.console)) {
                when {
                    d == null -> if (model.offline == null) CircularProgressIndicator(Modifier.align(Alignment.Center))
                    !d.console -> Hint("Für die Konsole fehlt das Recht.", Modifier.padding(14.dp))
                    lines?.isEmpty() == true -> Hint("Noch keine Ausgabe.", Modifier.padding(14.dp))
                    else -> SelectionContainer {
                        LazyColumn(Modifier.fillMaxSize().padding(12.dp, 10.dp), list) {
                            itemsIndexed(lines.orEmpty()) { _, text -> Text(text, style = consoleText) }
                        }
                    }
                }
            }
            if (d?.command == true) CommandLine(model, s, line, { line = it }) {
                follow = true
                load()
            }
        }
    }
}

@Composable
private fun CommandLine(model: Model, s: Server, line: String, change: (String) -> Unit, sent: suspend () -> Unit) {
    val before = model.commands[s.id].orEmpty()
    if (before.isNotEmpty()) Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) { before.forEach { Chip(it, false) { change(it) } } }
    fun send() {
        val text = line.trim()
        if (text.isEmpty()) return
        change("")
        model.command(s.id, text, sent)
    }
    Field(
        "Befehl an den Server", line, last = true, mono = true, enabled = model.offline == null, onDone = ::send,
        trailing = { IconButton(::send, enabled = line.isNotBlank()) { Icon(Icons.send, "Senden", tint = if (line.isBlank()) Ink.muted else MaterialTheme.colorScheme.primary) } },
    ) { change(it.take(500)) }
}

@Composable
fun Chip(text: String, on: Boolean, modifier: Modifier = Modifier, click: () -> Unit) = Box(
    modifier.clip(RoundedCornerShape(20.dp)).background(if (on) MaterialTheme.colorScheme.primary.copy(alpha = 0.22f) else Ink.soft)
        .clickable(role = Role.Button, onClick = click).semantics { selected = on }.heightIn(min = 38.dp).padding(horizontal = 14.dp),
    Alignment.Center,
) { Text(text, color = if (on) MaterialTheme.colorScheme.secondary else Ink.text, maxLines = 1, style = MaterialTheme.typography.labelMedium) }

// --- players ---

@Composable
private fun PlayersPage(model: Model, s: Server) {
    var crowd by remember(s.id) { mutableStateOf<Crowd?>(null) }
    var sure by remember { mutableStateOf<Pair<String, Player>?>(null) }
    suspend fun load() {
        model.ask { Crowd(it.get("server/${s.id}/players")) }?.let { crowd = it }
    }
    Every(10_000, s.id, s.players, s.running) { load() }
    val c = crowd ?: return Box(Modifier.fillMaxWidth().padding(40.dp), Alignment.Center) { if (model.offline == null) CircularProgressIndicator() }
    val count = c.players.size + c.more
    val online = model.offline == null
    fun act(what: String, p: Player) = model.send("server/${s.id}/player", "do" to what, "player" to p.key) { load() }

    Heading(if (!c.running) "Der Server läuft nicht" else if (count == 0) "Niemand online" else "$count Spieler online")
    if (c.error.isNotEmpty()) Message(c.error)
    c.players.forEach { p ->
        Panel {
            Text(p.name, style = MaterialTheme.typography.titleMedium)
            if (p.info.isNotEmpty()) Hint("Online ${p.info}")
            if (p.key.isNotEmpty() && (c.kick || c.ban)) Row(Modifier.padding(top = 12.dp), Arrangement.spacedBy(10.dp)) {
                if (c.kick) Action("Kicken", Modifier.weight(1f), enabled = online) { sure = "kick" to p }
                if (c.ban) Action("Bannen", Modifier.weight(1f), Kind.Danger, enabled = online) { sure = "ban" to p }
            }
        }
    }
    if (c.more > 0) Hint(
        when {
            c.more == 1 -> if (c.players.isEmpty()) "Es ist 1 Spieler online, dessen Namen der Server nicht verrät." else "Dazu kommt 1 Spieler, dessen Namen der Server nicht verrät."
            c.players.isEmpty() -> "Es sind ${c.more} Spieler online, deren Namen der Server nicht verrät."
            else -> "Dazu kommen ${c.more} Spieler, deren Namen der Server nicht verrät."
        },
    )
    if (c.note.isNotEmpty()) Hint(c.note)
    if (c.banned.isNotEmpty()) {
        Heading("Gebannt")
        c.banned.forEach { p ->
            Panel {
                Text(p.name, style = MaterialTheme.typography.titleMedium)
                Hint("Gebannt ${p.info}")
                if (c.unban) Action("Entsperren", Modifier.fillMaxWidth().padding(top = 12.dp), enabled = online && c.running) { act("unban", p) }
            }
        }
        Hint("Hier stehen nur Spieler, die über das Webinterface gebannt wurden.")
    }
    if (c.plan) {
        Heading("Neustart mit Ankündigung")
        Panel {
            if (c.restart.isNotEmpty()) {
                Text("Der Server startet um ${c.restart} Uhr neu.", style = MaterialTheme.typography.titleSmall)
                Hint("Geplant von ${c.by}")
                Action("Absagen", Modifier.fillMaxWidth().padding(top = 12.dp), Kind.Danger, enabled = online) { model.send("server/${s.id}/plan", "cancel" to "1") { load() } }
            } else {
                var minutes by rememberSaveable { mutableIntStateOf(15) }
                Hint("Die Spieler werden 15, 5 und 1 Minute vorher im Spiel gewarnt.")
                Row(Modifier.padding(vertical = 12.dp), Arrangement.spacedBy(8.dp)) { listOf(15, 5, 1).forEach { Chip("$it Min.", it == minutes) { minutes = it } } }
                Action("Neustart ankündigen", Modifier.fillMaxWidth(), Kind.Main, enabled = online && c.running) { model.send("server/${s.id}/plan", "minutes" to "$minutes") { load() } }
            }
        }
    }
    sure?.let { (what, p) ->
        if (what == "ban") Ask("${p.name} bannen?", if (c.unban) "Der Spieler kann nicht mehr beitreten, bis du ihn entsperrst." else "Der Spieler kann nicht mehr beitreten. Entsperren geht bei diesem Spiel nicht von hier aus.", "Bannen", no = { sure = null }) { act(what, p) }
        else Ask("${p.name} kicken?", "Der Spieler wird vom Server entfernt und kann wieder beitreten.", "Kicken", no = { sure = null }) { act(what, p) }
    }
}
