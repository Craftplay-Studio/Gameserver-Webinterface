# Android-App

Die App läuft ab Android 8 und braucht einen Master ab Version 0.31.0. Sie spricht nur mit dem Master, über dieselbe Adresse
wie der Browser.

## Anmelden

1. Adresse des Webinterface eingeben, zum Beispiel `gameserver.example.com` oder `203.0.113.10:9500`.
2. Benutzername und Passwort eingeben, bei Administratoren immer auch den Code aus der Authentifikator-App.
3. Bei einem selbst erstellten Zertifikat zeigt die App einmal den Fingerabdruck. Ändert er sich später, warnt sie.

User landen bei ihren Servern, Administratoren in der Übersicht. Wer noch keinen Authentifikator hat und Administrator ist,
richtet ihn zuerst im Browser ein.

## Angemeldet bleiben

Die App speichert nicht das Passwort, sondern einen Schlüssel für dieses Handy. Er gilt 30 Tage nach der letzten Benutzung,
bei Administratoren 7 Tage. Unter „Mein Konto“ stehen alle Handys, dort meldest du ein verlorenes ab. Administratoren können
das für jeden User in der Benutzerverwaltung tun. Ein neues Passwort meldet alle anderen Handys ab.

Für Administratoren fragt die App beim Öffnen und nach einer Minute im Hintergrund nach Fingerabdruck, Gesicht oder PIN.
User schalten das unter „Konto“ selbst ein.

## Bauen

Nötig sind JDK 21, Gradle 8.14 und das Android-SDK (Plattform 36). `ANDROID_HOME` zeigt auf das SDK.

    cd android
    gradle testDebugUnitTest lintDebug
    gradle assembleRelease      # app/build/outputs/apk/release

Die Version kommt aus `packaging/build-deb.sh`.

Eine APK lässt sich nur installieren, wenn sie unterschrieben ist, und ein Update nur mit demselben Schlüssel wie vorher. Der
Schlüssel liegt nicht in diesem Repository. Die Datei `signing.properties` nennt ihn, ihr Ort steht in der Umgebungsvariablen
`GSW_SIGNING`:

    file=/pfad/gameserver-app.jks
    alias=gameserver
    password=…

`LiveTest` bedient die ganze App gegen einen laufenden Master mit Testdaten. Ohne `GSW_LIVE` wird er übersprungen.
