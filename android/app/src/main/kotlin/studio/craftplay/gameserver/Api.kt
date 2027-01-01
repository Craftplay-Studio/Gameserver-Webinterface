package studio.craftplay.gameserver

import android.annotation.SuppressLint
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONException
import org.json.JSONObject
import java.io.IOException
import java.io.InputStream
import java.net.ConnectException
import java.net.HttpURLConnection
import java.net.SocketTimeoutException
import java.net.URL
import java.net.URLEncoder
import java.net.UnknownHostException
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.SSLPeerUnverifiedException
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

/** What the master understands. A higher number there means that this app is too old. */
const val API_VERSION = 1

/** [code] is "login" or "password" when the master asks for that, "offline" without a connection. */
class ApiError(message: String, val code: String = "") : Exception(message)

/** The certificate is not signed by a known authority, or not by the one from last time. */
class UnknownCertificate(val fingerprint: String) : Exception()

fun fingerprint(cert: X509Certificate): String =
    MessageDigest.getInstance("SHA-256").digest(cert.encoded).joinToString(":") { "%02X".format(it) }

/** Makes "https://host[:port]" from what somebody typed, or null. */
fun cleanAddress(typed: String): String? {
    val text = typed.trim().removePrefix("https://").removePrefix("http://").substringBefore('/').lowercase()
    if (!Regex("""([a-z0-9]([a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:]+])(:\d{1,5})?""").matches(text)) return null
    val port = text.substringAfterLast("]").substringAfter(':', "")
    if (port.isNotEmpty() && port.toInt() !in 1..65535) return null
    return "https://$text"
}

private fun systemTrust(): X509TrustManager {
    val factory = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
    factory.init(null as KeyStore?)
    return factory.trustManagers.filterIsInstance<X509TrustManager>().first()
}

/** Accepts the certificate the user confirmed and those every browser accepts. */
@SuppressLint("CustomX509TrustManager")
private class PinnedTrust(private val pin: String) : X509TrustManager {
    private val system = systemTrust()
    var refused: X509Certificate? = null

    override fun checkClientTrusted(chain: Array<X509Certificate>, type: String) = throw CertificateException()

    override fun checkServerTrusted(chain: Array<X509Certificate>, type: String) {
        if (pin.isNotEmpty() && fingerprint(chain[0]) == pin) return
        try {
            system.checkServerTrusted(chain, type)
        } catch (e: CertificateException) {
            refused = chain[0]
            throw e
        }
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = system.acceptedIssuers
}

/** Talks to one master. [pin] is the fingerprint of a confirmed certificate, [key] the key of this device. */
class Api(private val base: String, private val pin: String = "", private val key: String = "") {
    private val trust = PinnedTrust(pin)
    private val sockets: SSLSocketFactory = SSLContext.getInstance("TLS").apply { init(null, arrayOf(trust), null) }.socketFactory
    private val names = HostnameVerifier { host, session ->
        val cert = session.peerCertificates.firstOrNull() as? X509Certificate
        cert != null && pin.isNotEmpty() && fingerprint(cert) == pin ||
            HttpsURLConnection.getDefaultHostnameVerifier().verify(host, session).also { if (!it) trust.refused = cert }
    }

    private fun <T> open(path: String, form: List<Pair<String, String>>?, read: (HttpURLConnection) -> T): T {
        val connection = URL(base + path).openConnection() as HttpsURLConnection
        try {
            connection.sslSocketFactory = sockets
            connection.hostnameVerifier = names
            connection.instanceFollowRedirects = false // the key stays with this master
            connection.connectTimeout = 10_000
            connection.readTimeout = if (form == null) 20_000 else 150_000 // stopping a server takes a while
            if (key.isNotEmpty()) connection.setRequestProperty("Authorization", "Bearer $key")
            if (form != null) {
                val body = form.joinToString("&") { (k, v) -> URLEncoder.encode(k, "UTF-8") + "=" + URLEncoder.encode(v, "UTF-8") }.toByteArray()
                connection.requestMethod = "POST"
                connection.doOutput = true
                connection.setRequestProperty("Content-Type", "application/x-www-form-urlencoded")
                connection.setFixedLengthStreamingMode(body.size)
                connection.outputStream.use { it.write(body) }
            }
            connection.responseCode
            return read(connection)
        } catch (e: SSLException) {
            val cert = trust.refused
            trust.refused = null
            if (cert != null) throw UnknownCertificate(fingerprint(cert))
            if (e is SSLPeerUnverifiedException) throw ApiError("Das Zertifikat gehört nicht zu dieser Adresse.", "offline")
            throw ApiError("Unter dieser Adresse gibt es keine sichere Verbindung. Fehlt vielleicht der Port?", "offline")
        } catch (e: UnknownHostException) {
            throw ApiError("Diese Adresse wurde nicht gefunden. Stimmt sie, und bist du mit dem Internet verbunden?", "offline")
        } catch (e: ConnectException) {
            throw ApiError("Unter dieser Adresse antwortet niemand. Fehlt vielleicht der Port?", "offline")
        } catch (e: SocketTimeoutException) {
            throw ApiError("Das Webinterface antwortet nicht.", "offline")
        } catch (e: IOException) {
            throw ApiError("Die Verbindung wurde unterbrochen.", "offline")
        } finally {
            connection.disconnect()
        }
    }

    private suspend fun call(path: String, form: List<Pair<String, String>>?): JSONObject = withContext(Dispatchers.IO) {
        open("/api/v1/$path", form) { c ->
            val code = c.responseCode
            if (code in 300..399) throw ApiError("Diese Adresse leitet weiter. Gib bitte die Adresse ein, die dein Browser am Ende anzeigt.")
            val text = (if (code < 400) c.inputStream else c.errorStream)?.use { it.limited(8 shl 20).decodeToString() }.orEmpty()
            val json = try {
                if (c.contentType.orEmpty().startsWith("application/json")) JSONObject(text) else null
            } catch (_: JSONException) {
                null
            }
            when {
                code < 400 && json != null -> json
                json != null -> throw ApiError(json.optString("error").ifEmpty { "Fehler $code" }, json.optString("code"))
                code == 404 || code < 400 -> throw ApiError("Das Webinterface kennt die App noch nicht. Es braucht mindestens Version 0.31.0.")
                code >= 500 -> throw ApiError("Das Webinterface hat ein Problem (Fehler $code).", "offline")
                else -> throw ApiError(text.trim().take(300).ifEmpty { "Fehler $code" })
            }
        }
    }

    suspend fun get(path: String): JSONObject = call(path, null)

    /** Returns what the master says about it. */
    suspend fun post(path: String, vararg form: Pair<String, String>): JSONObject = call(path, form.toList())

    suspend fun picture(path: String): ByteArray = withContext(Dispatchers.IO) {
        open(path, null) { c ->
            if (c.responseCode != 200) throw ApiError("Kein Bild")
            c.inputStream.use { it.limited(8 shl 20) }
        }
    }
}

private fun InputStream.limited(max: Int): ByteArray {
    val out = java.io.ByteArrayOutputStream()
    val buffer = ByteArray(16 * 1024)
    while (true) {
        val n = read(buffer)
        if (n < 0) return out.toByteArray()
        out.write(buffer, 0, n)
        if (out.size() > max) throw IOException("zu groß")
    }
}
