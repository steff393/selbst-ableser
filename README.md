# selbst-ableser

**selbst-ableser** liest Funkzähler (wM-Bus / OMS) lokal aus, archiviert die verschlüsselten
Telegramme und wertet sie zu einer monatlichen Verbrauchsinformation (UVI) für Heizkostenverteiler,
Wärmemengen-, Warmwasser- und Kaltwasserzähler aus.  

Das Projekt richtet sich an Eigentümer & Mieter, die ihre Verbrauchsdaten **selbst**, **lokal** und **datenschutzfreundlich** erfassen möchten – ohne Cloud-Zwang oder externe Dienste.  

> 👉 **Anleitungen, Geräte und Hilfe zur Einrichtung: [selbst-ableser.de](https://www.selbst-ableser.de)**  
> Wer einfach loslegen möchte, ist dort am besten aufgehoben. Dieses Repository enthält den
> Quellcode für alle, die selbst bauen, prüfen oder mitentwickeln möchten.

---

## Funktionen

* 📡 Empfang von Funkzählern nach **wM-Bus** / **OMS**
* 🐹 Vollständig in **Go** geschrieben — ein statisches Binary, keine Laufzeit-Abhängigkeiten
* 🍓 Für den Dauerbetrieb auf einem **Raspberry Pi** ausgelegt (SD-Karten-schonend)
* 🧮 Verbrauchsberechnung inkl. HKV-Stichtagsreset, Faktoren, Warmwasser-/Kaltwasserzählern
* 🌐 Weboberfläche für Zugriff, Auswertung und Betriebsparameter
* 🧩 Modular erweiterbar (weitere Zählertypen, Ausgaben, Schnittstellen)
* 🏠 Ein oder mehrere Empfänger, ein oder mehrere Geräte — vom Einzelhaushalt bis zur
  räumlich verteilten Anlage

---

## Architektur in Kürze

Zwei eigenständige Go-Module, ausschließlich über eine authentifizierte Netzwerkschnittstelle
gekoppelt — keine gemeinsame Datenbank, kein gemeinsamer Dateizugriff:

* **Collector** — empfängt Telegramme, prüft Rahmen, meldet sie an den Evaluator. Besitzt
  strukturell kein Schlüsselmaterial, keine Stammdaten, keine Zugangsdaten.
* **Evaluator** — entschlüsselt das Archiv, berechnet Verbräuche, stellt die Weboberfläche
  bereit und verwaltet die Betriebsparameter jedes Collectors.


Details, Bedrohungsmodell und Entwurfsentscheidungen: [docs/architektur.md](docs/architektur.md).

---

## Voraussetzungen

* Go **1.26+** (alternativ: fertige Binaries, siehe Releases)
* Unterstützte wM-Bus-Funkadapter: 
  * IMST [iU891A-XL](https://shop.imst.de/wireless-solutions/usb-radio-products/89/bundle-iu891a-xl-wireless-m-bus-usb-adapter-868-mhz-w.-antenna)
  * IMST iU893A-XL — wird nicht automatisch erkannt, daher mit `-port` angeben (z. B. `-port /dev/ttyACM0`)
  * Innotas [Mobile Datensammler](https://www.innotas.de/mobile-datensammler), basierend auf Radiocraft RC1180-MBUS3
  * RTL-SDR-Sticks (z. B. Nooelec NESDR) über [rtl_433](https://github.com/merbanan/rtl_433) — `-receiver rtl433`; rtl_433 wird separat installiert und ist nicht Teil dieser Verteilung
* Windows oder Linux 

Ohne eigenen Rechner und USB-Empfänger: Der [funk-ableser](https://selbst-ableser.de/funk-ableser.html)
ist ein eigenständiges Empfangsgerät von selbst-ableser.de.

---

## Getestete Zähler

Mit echten Telegrammen geprüft:

| Art | Getestet mit |
|---|---|
| Heizkostenverteiler | Techem, Qundis Q caloric 5.5 |
| Wärmemengenzähler | Qundis Q heat 5.5, Engelmann SensoStar A, Itron/Allmess (Funkmodul hMIURF V2) |
| Warm- und Kaltwasserzähler | Engelmann Waterstar M, Lorenz |
| Hauswasserzähler | Sensus iPerl |

Andere OMS-konforme Zähler funktionieren in der Regel ebenfalls. Telegramme neuer Zählertypen
sind willkommen.

---

## Installation und erste Schritte

[Schnellstart Windows](docs/quickstart.md)

---

## Sicherheit & Datenschutz

**selbst-ableser** verfolgt einen klaren Ansatz:

* 📉 Datensparsamkeit — keine personenbezogenen Daten nötig für Erfassung und Auswertung
* 🏠 Lokale Verarbeitung, keine automatische Cloud-Anbindung
* 🔐 Volle Kontrolle über die eigenen Messdaten

Ideal für private Anwender, Vermieter oder Bastler, die ihre Zählerdaten selbst auslesen möchten.  

---

## Screenshots

<img alt="Live-Ansicht" src="https://github.com/user-attachments/assets/b4d5f4c3-23cf-41e0-bedc-1051e5075612" />
<br><br>
<img alt="Übersicht" src="https://github.com/user-attachments/assets/1cb33c9c-c705-4ccb-9c01-507031eb98f3" />

---

## Projektstatus

🚧 **In Entwicklung** — vollständig neu geschrieben in Go (vormals Python-Prototyp).
Funktionen und Schnittstellen können sich noch ändern.

---

## Lizenz

Siehe [LICENSE](LICENSE): freie Nutzung für private, nicht-kommerzielle Zwecke. Für
kommerzielle Nutzung ist eine gesonderte Lizenz beim Autor erforderlich.

---

## Name

**selbst-ableser** – weil deine Daten dir gehören.
