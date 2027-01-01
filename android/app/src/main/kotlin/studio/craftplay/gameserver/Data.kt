package studio.craftplay.gameserver

import org.json.JSONArray
import org.json.JSONObject

// What the master tells, see internal/master/app.go.

fun JSONArray?.objects(): List<JSONObject> = List(this?.length() ?: 0) { this!!.getJSONObject(it) }
fun JSONArray?.texts(): List<String> = List(this?.length() ?: 0) { this!!.getString(it) }

data class Brand(val name: String = "Gameserver", val color: String = "#ff7a5c", val logo: String = "") {
    constructor(j: JSONObject) : this(j.getString("name"), j.getString("color"), j.optString("logo"))
}

data class Server(
    val id: Long, val name: String, val game: String, val address: String, val owner: String, val slave: String,
    val kind: String, val state: String, val look: String, val left: String, val right: String, val percent: Int,
    val players: Int, val count: String, val full: Int, val cpu: String, val mem: String,
    val color: String, val card: String, val hero: String, val cover: String, val may: Boolean, val message: String,
) {
    constructor(j: JSONObject) : this(
        j.getLong("id"), j.getString("name"), j.getString("game"), j.getString("address"), j.optString("owner"), j.optString("slave"),
        j.getString("kind"), j.getString("text"), j.getString("class"), j.getString("left"), j.getString("right"), j.getInt("percent"),
        j.getInt("players"), j.getString("count"), j.getInt("full"), j.getString("cpu"), j.getString("mem"),
        j.optString("color"), j.optString("card"), j.optString("hero"), j.optString("cover"), j.getBoolean("may"), j.optString("message"),
    )

    val running get() = kind == "running"
    val startable get() = kind == "stopped" || kind == "error"
}

data class Load(val label: String, val text: String, val percent: Int, val hot: Boolean)

data class Slave(val name: String, val host: String, val up: Boolean, val load: List<Load>)

data class Home(val version: String, val api: Int, val name: String, val role: String, val brand: Brand, val headline: String, val servers: List<Server>, val slaves: List<Slave>) {
    constructor(j: JSONObject) : this(
        j.getString("version"), j.getInt("api"), j.getString("name"), j.getString("role"), Brand(j.getJSONObject("brand")), j.getString("headline"),
        j.optJSONArray("servers").objects().map { Server(it) },
        j.optJSONArray("slaves").objects().map { s ->
            Slave(s.getString("name"), s.getString("host"), s.getBoolean("up"), s.optJSONArray("load").objects().map {
                Load(it.getString("label"), it.getString("text"), it.getInt("percent"), it.getBoolean("hot"))
            })
        },
    )
}

data class Detail(
    val server: Server, val ramMB: Int, val slots: Int, val cores: Int, val console: Boolean, val command: Boolean, val install: Boolean,
    val pages: Set<String>, val plans: List<String>,
) {
    constructor(j: JSONObject) : this(
        Server(j), j.getInt("ram"), j.optInt("slots"), j.optInt("cores"), j.getBoolean("console"), j.getBoolean("command"), j.getBoolean("install"),
        j.optJSONArray("pages").objects().map { it.getString("value") }.toSet(), j.optJSONArray("plans").texts(),
    )
}

data class Player(val key: String, val name: String, val info: String) {
    constructor(j: JSONObject) : this(j.getString("key"), j.getString("name"), j.optString("info"))
}

data class Crowd(
    val running: Boolean, val players: List<Player>, val more: Int, val kick: Boolean, val ban: Boolean, val unban: Boolean, val banned: List<Player>,
    val plan: Boolean, val restart: String, val by: String, val note: String, val error: String,
) {
    constructor(j: JSONObject) : this(
        j.getBoolean("running"), j.optJSONArray("players").objects().map { Player(it) }, j.getInt("more"), j.getBoolean("kick"), j.getBoolean("ban"),
        j.getBoolean("unban"), j.optJSONArray("banned").objects().map { Player(it) }, j.getBoolean("plan"), j.optString("restart"), j.optString("by"),
        j.optString("note"), j.optString("error"),
    )
}

data class Sample(val time: Long, val cpu: Int, val mem: Int)

data class Usage(val samples: List<Sample>, val step: Int, val maxCpu: Int, val maxMem: Int) {
    constructor(j: JSONObject) : this(
        j.optJSONArray("samples").objects().map { Sample(it.getLong("t"), it.getInt("cpu"), it.getInt("mem")) },
        j.getInt("step"), j.optInt("maxCPU"), j.optInt("maxMem"),
    )
}

data class Phone(val id: Long, val name: String, val seen: String, val current: Boolean)
data class Place(val host: String, val port: Int, val fingerprint: String, val servers: List<String>)

data class Own(val name: String, val email: String, val role: String, val totp: Boolean, val sftp: Boolean, val places: List<Place>, val phones: List<Phone>) {
    constructor(j: JSONObject) : this(
        j.getString("name"), j.getString("email"), j.getString("role"), j.getBoolean("totp"), j.getBoolean("sftp"),
        j.optJSONArray("places").objects().map { Place(it.getString("host"), it.getInt("port"), it.optString("fingerprint"), it.optJSONArray("servers").texts()) },
        j.optJSONArray("devices").objects().map { Phone(it.getLong("id"), it.getString("name"), it.getString("seen"), it.getBoolean("this")) },
    )
}
