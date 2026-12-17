# Stand von Schulkern

Diese Seite sagt in einfachen Worten, was Schulkern heute kann und was als Nächstes kommt. Sie richtet sich an Lehrpersonen, Eltern, Schüler:innen und alle, die die Software ausprobieren möchten. Die technische Planung steht in [PLAN.md](PLAN.md), die Arbeit der nächsten Wochen als Stories auf dem [Board](https://github.com/users/helios57/projects/2) (die oberste Karte unter «Bereit» kommt als Nächstes), die offenen Fragen an die Schule und an Luc stehen als [Issues mit dem Label «frage»](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage) auf GitHub. Zu jeder Frage gibt es einen Vorschlag, und ein einfaches «ja» als Kommentar genügt als Antwort. Wünsche und Fehler lassen sich dort mit einem kurzen Formular als neues Issue melden.

## Ausprobieren

Die öffentliche Demo läuft auf **[schulkern.ch](https://schulkern.ch)**. Ein Konto braucht es nicht: Auf der Startseite wählt man eine Rolle (zum Beispiel Lehrperson und Coach, Schüler:in, Eltern, Schulleitung oder Sekretariat) und ist direkt angemeldet. Mit *Rolle wechseln* geht es zurück zur Auswahl. Alle Daten sind erfunden (die *Spiel-Schule*), und die Demo wird jede Nacht zurückgesetzt. Rückmeldungen gehen über den Knopf *Feedback* unten am Bildschirmrand, gerne mit Screenshot.

## Was fertig ist

### Grundlagen

- Anmeldung mit Anmeldelink oder Passwort, zweiter Faktor für Mitarbeitende, andere Geräte abmelden. Die Anmeldung mit Google oder dem Schulkonto ist gebaut, aber erst nach der Registrierung bei den Anbietern nutzbar; auf der Demo entfällt die Anmeldung ohnehin.
- Personen, Klassen und Familien: Klassenliste einlesen, Namen mit Begründung korrigieren, Einladungen verschicken, Kinder einem anderen Coach zuteilen (Coach und Eltern werden informiert).
- Schuljahr und Ferien, Wochenraster mit festen Blöcken, Räume und Fächer.
- Protokoll aller Änderungen für die Schulleitung.
- Deutsch, Französisch, Italienisch und Englisch; heller und dunkler Modus; auf dem Handy und am Computer.
- Feedback mit Screenshot direkt aus der App.

### Epochen: Module und Angebote (Lehrpersonen, Schulleitung)

- Module erfassen mit Beschreibung, Lernzielen und Wochenlektionen.
- Regeln setzen, zum Beispiel Stufe oder Voraussetzung. Regeln warnen nur, sie blockieren nie.
- Angebote für eine Epoche mit Zeit, Raum, Lehrpersonen und Platzzahl erstellen, freigeben und in die nächste Epoche kopieren.
- Ein freigegebenes Angebot bleibt änderbar: Wird Zeit, Raum oder Lehrperson geändert, werden alle Eingeschriebenen, ihre Eltern und Coaches automatisch informiert.
- Die Schulleitung sagt ein Angebot auch mit Eingeschriebenen ab oder teilt einzelne Schüler:innen in ein anderes Angebot um; alle Betroffenen werden informiert, ein bestätigter Plan bleibt bestätigt.
- Wird die Platzzahl erhöht, rücken Wartende automatisch nach.
- Die Schulleitung sieht den ganzen Katalog und kann Ausnahmen begründet freigeben.

### Epochen: Plan zusammenstellen (Schüler:innen, Eltern)

- Wochenplaner und Suchliste, gut auch auf dem Handy.
- Einschreiben, Schnuppern, Wunsch mit Alternative bei begrenzten Plätzen.
- Auslosung nach Anmeldeschluss, nachvollziehbar und fair; wer nachrückt, wird informiert.
- Entfernen innerhalb des Anmeldefensters, mit *Rückgängig*.
- Eigene Module vorschlagen.
- Eltern sehen *Meine Woche* ihres Kindes.

### Epochen: Coaching

- Coaches nehmen Einschreibungen mit Warnung an oder lehnen sie mit Kommentar ab.
- Sie entscheiden über Vorschläge für eigene Module.
- Sie schicken einen Plan mit Notiz zurück oder bestätigen ihn.
- **Ein bestätigter Plan ist verbindlich:** Die Schüler:in kann ihn nicht mehr selbst ändern. Wer etwas ändern möchte, spricht mit dem Coach. Der Coach kann den Plan zurückschicken oder für die Schüler:in ändern.

### Epochen: Listen, Kalender und Ausdrucke

- Teilnehmerlisten, Einschreibungen und Pläne als Datei (CSV) herunterladen; die Teilnehmerliste auch als PDF.
- Als PDF drucken: Kontrollblatt eines Angebots, Wochenplan einer Schüler:in, Wochenübersicht des Coachs und Modulkatalog einer Epoche, jeweils A4 hochkant mit dem Zeichen der Schule.
- *Blockzeiten*: das Tagesblatt zeigt pro Zeitfenster, wer wo ist, mit dem Schalter *nicht da* für das Sekretariat und für Lehrpersonen (für ihre Teilnehmenden und Coachees); auch als PDF zum Drucken.
- Der Kalender einer Schüler:in oder Familie lässt sich als Datei laden oder auf dem Handy abonnieren.
- Jede Person wählt, ob sie Benachrichtigungen einzeln oder als tägliche Zusammenfassung bekommt.
- Der Modulkatalog lässt sich aus einer Datei einlesen.
- Module und Angebote lassen sich auf eine Stufe an einem Standort eingrenzen; vorgewählt ist die Stufe der eigenen Klasse.
- Die Schulleitung gibt für jedes Paar von Standorten die Reisezeit in Minuten an. Ist die Pause zwischen zwei Angeboten an verschiedenen Standorten kürzer, gibt es eine Warnung, nie eine Sperre.
- Eine Lehrperson, die weder Coach noch Lehrperson eines Angebots ist, sieht den Plan nur dort, wo sie es darf; das Sekretariat sieht den Katalog nur lesend.

## Was als Nächstes kommt

In dieser Reihenfolge (die Punkte 3 und 4 sind die nächsten Meilensteine 2F und 2G):

1. **Rückmeldungen der Schulleitung (zuerst):** Coaches sehen die Wochenpläne ihrer Coachees in allen Epochen aller Schuljahre, vergangen, laufend und kommend; die Pläne früherer Schuljahre nur zum Ansehen. Jede Lehrperson kann den Plan jeder Schüler:in so ansehen, wie ihn der Coach sieht, aber ohne etwas zu ändern. Überhaupt sehen alle Lehrpersonen die schulischen Angaben aller Kinder (Pläne, Abschlüsse, Reflexionen, Berichte, Teilnehmerlisten, Ämtli), weil alle für alle Kinder verantwortlich sind; Gesundheitsangaben, Lohn, Rechnungen und Sorgerecht bleiben geschützt. Danach legt die Schulleitung in den Einstellungen die Stufen der Schule selbst fest, zum Beispiel Unterstufe, Mittelstufe und Oberstufe mit ihren Klassenstufen, und bei Bedarf auch eigene Bezeichnungen der Klassenstufen, und erstellt, benennt und archiviert die Klassen selbst, auch ohne Import; eine umbenannte Klasse behält ihren Namen auch nach dem nächsten Import. Dann eigene Zeitraster pro Standort und Stufe, zum Beispiel andere Anfangszeiten für die Mittelstufe an einem Standort; jede Schüler:in sieht im Wochenplaner das Raster ihres Standorts und ihrer Stufe und nur dessen Angebote. Coach und Schulleitung können die Stufe eines Kindes für das laufende Schuljahr von Hand ändern, wenn es während des Jahres in die nächste Stufe wechselt; Coach, Büro und Schulleitung können für einzelne Kinder die Angebote einer anderen Stufe am selben Standort freischalten, bis Ende Schuljahr. Die Klassenstufen lassen sich mit einem Klick *1H* bis *11H* nennen. Zuletzt eigene Arten von Angeboten pro Raster, mit selbst gewählten Namen und Farben. Eine Schule ohne Standorte und Stufen merkt davon nichts.
2. **Änderungen während der Epoche:** Absage-Anfragen der Lehrperson an die Schulleitung, Abmelde-Anfragen nach Anmeldeschluss (nur solange der Plan nicht bestätigt ist), mehrere Schüler:innen oder eine ganze Klasse auf einmal einschreiben.
3. **Abschlüsse und Reflexion:** Abschlussblätter mit zweitem Versuch, Bewertung der Lernziele, Selbstreflexion, Wochenrückblick, Zeiterfassung und persönliche Ziele.
4. **Berichte und Statistiken:** Epochenbericht, Jahresbericht, Statistiken für Coaches und Schulleitung, Gruppenübersicht zum Drucken.
5. **Umfragen:** Umfragen erstellen, anonym beantworten, Ergebnisse nach Abschluss ansehen. Sie brauchen die Serienbriefe; beide sind nicht dringend und folgen später.

Mit den Schritten 1 bis 4 ist die erste Testversion mit den Epochen vollständig; danach kommen Schulgeld und Mittagessen.

### Weitere Funktionen der Grundlagen

Diese kleineren Funktionen werden nach Absprache eingeschoben:

- **Abo- und Fahrausweise:** Sekretariat und Familien erfassen Ausweise, die Klassenlehrperson druckt die Liste für einen Ausflugstag.
- **Schularzt und Schulzahnarzt:** Das Sekretariat plant die Kontrollen pro Klasse und hakt ab; gespeichert werden nur Stand und Datum. Die Familien werden neutral informiert.
- **Serienbriefe:** Briefe an eine gefilterte Gruppe von Haushalten oder an Mitarbeitende, Vorschau, Versand per Mail oder als zweiseitiges Druck-PDF.
- **Klassenliste drucken:** nach Klassen gruppiert, mit Coach und Zwischensummen pro Stufe.
- **Weitere Anmeldeadressen** und verknüpfte Google- oder Microsoft-Konten.

### Die Phasen danach

1. **Phase 3, Rechnungen und Verpflegung:** Schulgeld mit Aufteilung auf mehrere Zahlende, QR-Rechnungen, Abgleich mit dem Bankkonto, Mahnungen, Gutschriften, Bescheinigung der Betreuungskosten; Mittagessen-Abos pro Wochentag, einzelne Tage ändern, Menüplan, Ansicht für die Küche auf dem Tablet.
2. **Phase 4, Lohn:** Ansätze pro Jahr, monatlicher Lohnlauf mit Freigabe, Lohnabrechnungen als PDF, Zahlungsdatei für die Bank, Quellensteuer-Liste, Lohnausweise und AHV-Jahresliste.
3. **Phase 5, Eigenes Erscheinungsbild und Halbtage:** Farben und Logo der Schule, Halbtagespläne (welche Halbtage ein Kind besucht) mit Änderungsgesuchen, Anmeldung mit Passkey, Klassenliste jede Nacht automatisch von einer Adresse der Schule abholen statt hochladen.
4. **Phase 6, Gesundheit, Absenzen, Bus und Betreuung:** Gesundheitsangaben mit Einwilligung (verschlüsselt), Förderangaben, eine Absenz meldet das Kind in einem Schritt auch bei Küche, Bus und Betreuung ab; Stellvertretungen bei Krankheit.
5. **Phase 7, Sicherheit:** Anwesenheitskontrolle, Alarm wenn ein Kind fehlt, spätes Kommen und frühes Abholen, Urlaubsgesuche, Notfallmeldung, Evakuation mit Zählung, Ausflugsmodus, Abholberechtigungen.
6. **Phase 8, Kommunikation:** Mitteilungen der Schule, Nachrichten mit Ruhezeiten, Elterngespräche buchen, Kalender des Kindes mit den Terminen aller Bereiche.
7. **Phase 9, Aufnahme und Austritt:** Anfragen, Schnuppertage, Warteliste und digitale Anmeldung neuer Kinder; Adress- und Sorgerechtsänderungen; Austritt während des Jahres.
8. **Phase 10, Datenschutz:** Auskunft und Löschung, Aufbewahrungsfristen, Microsoft 365 für die Oberstufe (nur mit Einwilligung).
9. **Phase 11, Version 1.0:** vollständiger Datenimport zum Start, Wechsel ins neue Schuljahr, Schülerlisten auf Anfrage, Ablauf bei Störungen.

Die Phasen 5 bis 10 folgen in dieser Reihenfolge; auf Wunsch der Schule kann sie sich noch ändern.
