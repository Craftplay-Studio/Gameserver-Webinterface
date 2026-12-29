-- Einstellungen des Servers. Zeilen mit -- am Anfang gelten nicht.
Server =
{
    Name = "{NAME}",
    Description = "",
    MaxPlayers = 100,
    -- Leer = offen für alle
    Password = "",
    BindIP = "",
    BindPort = 7777,
    -- In der Serverliste zeigen
    Announce = true,
    -- Millisekunden, bis eine tote Verbindung getrennt wird
    Timeout = 10000,
    SyncUpdate = 180,
    IKnowWhatImDoing = false
}

-- So oft melden Spieler ihre Position, in Millisekunden
SyncRates =
{
    Vehicle = 75,
    OnFoot = 120,
    Passenger = 1000,
    MountedGun = 250,
    StuntPosition = 350
}

-- Entfernung in Metern, ab der man andere sieht
Streamer =
{
    StreamDistance = 500
}

-- Sekunden, bis Fahrzeuge wieder auftauchen
Vehicle =
{
    DeathRespawnTime = 10,
    DeathRemove = false,
    UnoccupiedRespawnTime = 45,
    UnoccupiedRemove = false
}

Player =
{
    SpawnPosition = Vector3( -6550, 209, -3290 )
}

-- Module, die zu viele Fehler machen, werden beendet
Module =
{
    MaxErrorCount = 5,
    ErrorDecrementTime = 500,
    SendAutorunWhenEmpty = false
}

World =
{
    Time = 0.0,
    TimeStep = 1,
    WeatherSeverity = 0
}
