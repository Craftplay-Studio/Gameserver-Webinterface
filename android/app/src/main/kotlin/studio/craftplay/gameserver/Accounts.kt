package studio.craftplay.gameserver

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.content.edit
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.security.GeneralSecurityException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** One login at one master. [key] is the key of this device, never the password. */
data class Account(
    val id: String, val url: String, val pin: String, val key: String, val name: String, val role: String, val brand: Brand, val lock: Boolean,
) {
    val admin get() = role == "admin"
    val host get() = url.removePrefix("https://")
    val locked get() = admin || lock
}

/** Encrypts the accounts with a key that never leaves the protected storage of the phone. */
interface Safe {
    fun seal(plain: ByteArray): ByteArray
    fun open(sealed: ByteArray): ByteArray
}

class PhoneSafe : Safe {
    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(NAME, null) as? SecretKey)?.let { return it }
        val spec = KeyGenParameterSpec.Builder(NAME, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply { init(spec) }.generateKey()
    }

    override fun seal(plain: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(MODE).apply { init(Cipher.ENCRYPT_MODE, key()) }
        return cipher.iv + cipher.doFinal(plain)
    }

    override fun open(sealed: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(MODE).apply { init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, sealed, 0, 12)) }
        return cipher.doFinal(sealed, 12, sealed.size - 12)
    }

    private companion object {
        const val NAME = "accounts"
        const val MODE = "AES/GCM/NoPadding"
    }
}

class Accounts(context: Context, private val safe: Safe) {
    private val prefs = context.getSharedPreferences("accounts", Context.MODE_PRIVATE)
    private val folder = File(context.filesDir, "stand")

    var last: String
        get() = prefs.getString("last", "").orEmpty()
        set(value) = prefs.edit { putString("last", value) }

    fun load(): List<Account> {
        val sealed = prefs.getString("list", null) ?: return emptyList()
        val text = try {
            safe.open(Base64.decode(sealed, Base64.NO_WRAP)).decodeToString()
        } catch (_: GeneralSecurityException) {
            return emptyList() // Android threw the key away, so everybody signs in again
        } catch (_: IllegalArgumentException) {
            return emptyList()
        }
        return JSONArray(text).objects().map {
            Account(it.getString("id"), it.getString("url"), it.getString("pin"), it.getString("key"), it.getString("name"), it.getString("role"),
                Brand(it.getString("brand"), it.getString("color"), it.getString("logo")), it.getBoolean("lock"))
        }
    }

    fun save(list: List<Account>) {
        val json = JSONArray(list.map {
            JSONObject().put("id", it.id).put("url", it.url).put("pin", it.pin).put("key", it.key).put("name", it.name).put("role", it.role)
                .put("brand", it.brand.name).put("color", it.brand.color).put("logo", it.brand.logo).put("lock", it.lock)
        })
        prefs.edit { putString("list", Base64.encodeToString(safe.seal(json.toString().toByteArray()), Base64.NO_WRAP)) }
        folder.listFiles()?.filter { f -> list.none { it.id == f.name } }?.forEach { it.delete() }
    }

    /** The last list of servers, for times without a connection. */
    fun remember(account: Account, home: JSONObject) {
        try {
            folder.mkdirs()
            File(folder, account.id).writeBytes(safe.seal(home.toString().toByteArray()))
        } catch (_: IOException) {
        } catch (_: GeneralSecurityException) {
        }
    }

    /** With the time when it was true. */
    fun remembered(account: Account): Pair<Home, Long>? {
        val file = File(folder, account.id)
        return try {
            if (file.exists()) Home(JSONObject(safe.open(file.readBytes()).decodeToString())) to file.lastModified() else null
        } catch (_: IOException) {
            null
        } catch (_: GeneralSecurityException) {
            null
        } catch (_: JSONException) {
            null
        }
    }
}
