package studio.craftplay.gameserver

import android.app.Application
import android.os.Build
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONException
import java.util.UUID

enum class Tab { Overview, Servers, Own }

/** What the app knows. Screens only show it and call its functions. */
class Model(app: Application) : AndroidViewModel(app) {
    private val store = Accounts(app, safe())

    var accounts by mutableStateOf(store.load())
        private set
    var current by mutableStateOf(accounts.find { it.id == store.last } ?: accounts.firstOrNull())
        private set

    /** The login screen for a further account. */
    var adding by mutableStateOf(accounts.isEmpty())
    var suggestion by mutableStateOf<Account?>(null) // fills in the login screen
        private set

    var locked by mutableStateOf(current?.locked == true)
        private set
    private var hiddenSince = 0L

    var home by mutableStateOf<Home?>(null)
        private set
    var homeAt by mutableLongStateOf(0L) // when it was true
        private set
    var offline by mutableStateOf<String?>(null)
        private set
    var mustChange by mutableStateOf(false)
        private set

    var tab by mutableStateOf(Tab.Servers)
    var server by mutableStateOf<Long?>(null)

    /** Servers with an action on its way, and what it is. */
    val busy = mutableStateMapOf<Long, String>()
    var notice by mutableStateOf<Notice?>(null)

    /** Commands of this visit, newest first. Not stored, they can hold passwords. */
    val commands = mutableStateMapOf<Long, List<String>>()

    /** Not a data class, so the same text twice is shown twice. */
    class Notice(val text: String, val bad: Boolean)

    init {
        show(current)
    }

    fun say(text: String, bad: Boolean = false) {
        if (text.isNotEmpty()) notice = Notice(text, bad)
    }

    fun api(a: Account = current!!) = Api(a.url, a.pin, a.key)

    private fun show(a: Account?) {
        current = a
        home = null
        server = null
        offline = null
        mustChange = false
        busy.clear()
        commands.clear()
        store.last = a?.id.orEmpty()
        if (a == null) {
            adding = true
            return
        }
        tab = if (a.admin) Tab.Overview else Tab.Servers
        store.remembered(a)?.let { (h, at) ->
            home = h
            homeAt = at
        }
    }

    fun use(a: Account) {
        if (a.id == current?.id) return
        val wasOpen = !locked && current?.locked == true
        show(a)
        locked = a.locked && !wasOpen
    }

    fun unlocked() {
        locked = false
    }

    fun hidden() {
        hiddenSince = SystemClock.elapsedRealtime()
    }

    fun visible() {
        if (current?.locked == true && hiddenSince > 0 && SystemClock.elapsedRealtime() - hiddenSince > 60_000) locked = true
        hiddenSince = 0
    }

    private fun change(a: Account) {
        accounts = accounts.map { if (it.id == a.id) a else it }
        store.save(accounts)
        if (current?.id == a.id) current = a
    }

    fun setLock(on: Boolean) = change(current!!.copy(lock = on))

    /** Signs in and keeps the account. Throws like [Api]. */
    suspend fun login(url: String, pin: String, brand: Brand, name: String, password: String, code: String) {
        val device = listOf(Build.MANUFACTURER, Build.MODEL).joinToString(" ").replaceFirstChar { it.uppercase() }
        val answer = Api(url, pin).post("login", "name" to name, "password" to password, "code" to code, "device" to device)
        val known = accounts.find { it.url == url && it.name.equals(answer.getString("name"), true) }
        val a = Account(known?.id ?: UUID.randomUUID().toString(), url, pin, answer.getString("key"), answer.getString("name"), answer.getString("role"), brand, known?.lock == true)
        if (known != null) {
            // Signed in twice, so the previous key is not needed any more.
            viewModelScope.launch {
                try {
                    api(known).post("logout")
                } catch (_: ApiError) {
                } catch (_: UnknownCertificate) {
                }
            }
        }
        accounts = accounts.filter { it.id != a.id } + a
        store.save(accounts)
        show(a)
        suggestion = null
        adding = false
        locked = false // just typed the password
    }

    fun logout() {
        val a = current ?: return
        viewModelScope.launch {
            try {
                api(a).post("logout")
            } catch (e: ApiError) {
                if (e.code != "login") say("Das Webinterface war nicht erreichbar. Melde das Gerät dort unter „Mein Konto“ ab.", true)
            } catch (_: UnknownCertificate) {
            }
        }
        forget(a)
    }

    private fun forget(a: Account) {
        accounts = accounts.filter { it.id != a.id }
        store.save(accounts)
        val next = accounts.firstOrNull()
        show(next)
        locked = next?.locked == true
    }

    /** Shows an error, or does what the master asks for. [quiet] is for questions that repeat anyway. */
    private fun failed(a: Account, e: Exception, quiet: Boolean) {
        if (current?.id != a.id) return
        when {
            e is UnknownCertificate -> offline = "Das Zertifikat des Webinterface hat sich geändert. Melde dich nur neu an, wenn du weißt, warum."
            e is ApiError && e.code == "login" -> {
                forget(a)
                suggestion = a
                adding = true
                say("Dieses Gerät wurde abgemeldet. Bitte melde dich neu an.", true)
            }
            e is ApiError && e.code == "password" -> mustChange = true
            e is ApiError && e.code == "offline" && quiet -> offline = e.message
            e is JSONException -> say("Das Webinterface antwortet anders als erwartet. Ist die App aktuell?", true)
            else -> say(e.message.orEmpty(), true)
        }
    }

    /** Runs [work] for the current account and reports errors. Returns null if it failed. */
    suspend fun <T> ask(quiet: Boolean = true, work: suspend (Api) -> T): T? {
        val a = current ?: return null
        return try {
            work(api(a)).also { if (current?.id == a.id) offline = null }.takeIf { current?.id == a.id }
        } catch (e: ApiError) {
            failed(a, e, quiet)
            null
        } catch (e: UnknownCertificate) {
            failed(a, e, quiet)
            null
        } catch (e: JSONException) {
            failed(a, e, quiet)
            null
        }
    }

    suspend fun refresh() {
        val a = current ?: return
        ask { api ->
            val json = api.get("home")
            val h = Home(json)
            withContext(Dispatchers.IO) { store.remember(a, json) }
            h
        }?.let { h ->
            mustChange = false
            home = h
            homeAt = System.currentTimeMillis()
            if (h.api > API_VERSION) offline = "Diese App ist zu alt für das Webinterface. Bitte installiere die neue Version."
            if (h.brand != a.brand || h.role != a.role || h.name != a.name) change(current!!.copy(brand = h.brand, role = h.role, name = h.name))
        }
    }

    /** Sends a form and shows the answer. [done] runs if it worked. */
    fun send(path: String, vararg form: Pair<String, String>, servers: List<Long> = emptyList(), what: String = "", quietly: Boolean = false, done: suspend () -> Unit = {}) {
        servers.forEach { busy[it] = what }
        viewModelScope.launch {
            try {
                ask(quiet = false) { it.post(path, *form) }?.let {
                    if (!quietly) say(it.optString("ok"))
                    done()
                }
                if (servers.isNotEmpty()) refresh()
            } finally {
                servers.forEach { busy.remove(it) }
            }
        }
    }

    fun power(s: Server, action: String) = send("server/${s.id}/$action", servers = listOf(s.id), what = doing(action))

    fun powerAll(ids: List<Long>, action: String) =
        send("bulk", "do" to action, *ids.map { "id" to it.toString() }.toTypedArray(), servers = ids, what = doing(action))

    private fun doing(action: String) = when (action) {
        "start" -> "Startet"
        "stop" -> "Stoppt"
        else -> "Startet neu"
    }

    fun command(id: Long, line: String, done: suspend () -> Unit) {
        commands[id] = (listOf(line) + commands[id].orEmpty().filter { it != line }).take(8)
        send("server/$id/console", "line" to line, quietly = true, done = done)
    }

    companion object {
        /** Replaced in tests, which have no protected storage. */
        var safe: () -> Safe = { PhoneSafe() }
    }
}
