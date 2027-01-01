package studio.craftplay.gameserver

import org.junit.Assert.assertEquals
import org.junit.Test

class AddressTest {
    @Test
    fun addresses() {
        for ((typed, want) in listOf(
            "gameserver.example.com" to "https://gameserver.example.com",
            " https://Panel.Example.com:9500/login " to "https://panel.example.com:9500",
            "http://203.0.113.10:9500" to "https://203.0.113.10:9500", // never without encryption
            "[2001:db8::1]:8443" to "https://[2001:db8::1]:8443",
            "localhost" to "https://localhost",
            "" to null, "mein server" to null, "user@host" to null, "host:99999" to null, "host:" to null, "a b.de" to null, "x?y" to null,
        )) assertEquals(typed, want, cleanAddress(typed))
    }
}
