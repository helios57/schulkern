# Stand von Schulkern

Diese Seite sagt in einfachen Worten, was Schulkern heute kann und was als Nächstes kommt. Sie richtet sich an Lehrpersonen, Eltern, Schüler:innen und alle, die die Software ausprobieren möchten. Die technische Planung steht in [PLAN.md](PLAN.md), die Arbeit der nächsten Wochen als Stories auf dem [Board](https://github.com/users/helios57/projects/2) (die oberste Karte unter «Bereit» kommt als Nächstes), die offenen Fragen an die Schule und an Luc stehen als [Issues mit dem Label «frage»](https://github.com/helios57/schulkern/issues?q=is%3Aissue+is%3Aopen+label%3Afrage) auf GitHub. Zu jeder Frage gibt es einen Vorschlag, und ein einfaches «ja» als Kommentar genügt als Antwort. Wünsche und Fehler lassen sich dort mit einem kurzen Formular als neues Issue melden.

## Ausprobieren

Die öffentliche Demo läuft auf **[schulkern.ch](https://schulkern.ch)**. Ein Konto braucht es nicht: Auf der Startseite wählt man eine Rolle (zum Beispiel Lehrperson und Coach, Schüler:in, Eltern, Schulleitung oder Sekretariat) und ist direkt angemeldet. Mit *Rolle wechseln* geht es zurück zur Auswahl. Alle Daten sind erfunden (die *Spiel-Schule*), und die Demo wird jede Nacht und bei neuen Beispieldaten zurückgesetzt. Rückmeldungen gehen über den Knopf *Feedback* unten am Bildschirmrand, gerne mit Screenshot.

## Was fertig ist

### Grundlagen

- Anmeldung mit Anmeldelink oder Passwort, zweiter Faktor für Mitarbeitende, andere Geräte abmelden. Die Anmeldung mit Google oder dem Schulkonto ist gebaut, aber erst nach der Registrierung bei den Anbietern nutzbar; auf der Demo entfällt die Anmeldung ohnehin.
- **Passkeys:** im eigenen Konto hinzufügen und sich damit anmelden, ohne Mail und ohne Code; für Mitarbeitende gilt ein Passkey auch als zweiter Faktor.
- **Handy verloren:** Wer keinen zweiten Faktor mehr hat, kommt mit zwei Personen wieder ins Konto. Das Büro eröffnet die Wiederherstellung nach einer Kontrolle vor Ort, eine Schulleitung bewilligt sie.
- **Austritt von Mitarbeitenden:** Die Schulleitung plant den letzten Tag und die Nachfolge. An diesem Tag gehen Klassen, Coachees, Angebote und Module über, und alle Betroffenen werden informiert.
- **Mehrere Rollen:** Wer zum Beispiel unterrichtet und ein Kind an der Schule hat, wechselt im Kontomenü zwischen den Ansichten. Das Büro gibt einer Person mehrere Rollen, auf Wunsch ab und bis zu einem Datum; sie erfährt es und muss sich an dem Tag neu anmelden. *Schulleitung*, *Finanzen* und *Datenschutz* vergibt nur die Schulleitung. In den Einstellungen gibt die Schule den Rollen eigene Namen. Eigene Rollen mit weniger Rechten, Bereich für Bereich, sind beschrieben und kommen als Nächstes.
- Personen, Klassen und Familien: Klassenliste einlesen, Namen mit Begründung korrigieren, Einladungen verschicken, Kinder einem anderen Coach zuteilen (Coach und Eltern werden informiert).
- Schuljahr und Ferien, Wochenraster mit festen Blöcken, Räume und Fächer.
- Protokoll aller Änderungen für die Schulleitung.
- Deutsch, Französisch, Italienisch und Englisch; heller und dunkler Modus; auf dem Handy und am Computer.
- **Eigenes Erscheinungsbild:** Die Schulleitung wählt Farbe, Ecken, Schrift und Logo der Schule, die angebotenen Sprachen und die Anmeldearten. Auf der Demo geht alles ausser dem Hochladen eines Logos.
- Das Sekretariat gibt den Kalender einer Lehrperson oder eines Kindes heraus, als Datei oder als Link zum Abonnieren.
- **Halbtage:** Eltern sehen, welche Halbtage ihr Kind besucht, und fragen mit einer Vorschau eine Änderung an; die Schulleitung nimmt an oder lehnt mit Begründung ab, und beide Haushalte sehen es sofort. Die Schule legt die Regeln fest (Minimum pro Woche, Pflichthalbtage pro Stufe, Frist, Beginn mit einer Epoche); sie warnen und sperren nie.
- **Telefonliste und Klassenliste:** Lehrpersonen und das Büro finden unter *Personen* die Kontaktpersonen jedes Kindes mit Rolle und Nummer, auch über die Nummer, die gerade anruft. Die Klassenliste zeigt die Kinder nach Stufe und Klasse mit ihrem Coach, auch für ein anderes Schuljahr. Beide lassen sich nach Standort und Stufe filtern und als PDF drucken. Die Rollen (zum Beispiel Mutter oder Grossvater) legt die Schule selbst fest.
- **Mein Coach ist:** Unter *Personen* › *Coaches* stehen die Kinder unter ihrem Coach, auch für die Betreuung und als PDF zum Aufhängen. Das Büro wechselt den Coach direkt in der Zeile; eine Minute lang lässt sich das rückgängig machen, erst danach werden alle informiert. Die Schule stellt ein, ob jede Lehrperson Coach sein kann oder nur Personen mit der Rolle *Coach*.
- **Epochenpläne aller Coachees:** Unter *Coachees* › *Übersicht* stehen die Epochenpläne untereinander, pro Kind eine kleine Tabelle mit einer Zeile pro Tag. Leere Zeitfenster fallen als «frei» auf. *Alle Epochenpläne als PDF* druckt alle auf einmal, einzelne Kinder lassen sich abwählen. Filtern kann man nach Standort, Stufe, Coach, Klasse und Epoche. Coaches sehen die Kinder der Stufen und Standorte, an denen sie Coachees haben; Schulleitung und Sekretariat finden alle unter *Epochenpläne* im Menü. Für welche Stufen es die Übersicht gibt, stellt die Schulleitung unter *Epochen* ein.
- **Telefonnummern zum Abmachen:** Eltern geben unter *Post* Nummern mit einer Bezeichnung frei, höchstens drei pro Kind, und ziehen sie jederzeit zurück. Die Eltern der gleichen Stufe am gleichen Standort und das Team sehen sie. Das Büro kann Nummern für Eltern eintragen, die zugestimmt haben; die Eltern erfahren es. Ob eine Liste für eine Stufe oder eine Klasse gilt und wie viele Nummern möglich sind, stellt die Schule ein. Freigaben für die frühere Klassenliste gelten nicht weiter.
- **Absenzen:** Eltern melden ihr Kind unter *Alltag* mit einem Formular ab, für einen halben Tag, einen Tag oder mehrere, mit Grund und einer Notiz für die Lehrpersonen. Das Mittagessen wird automatisch abgemeldet. Der andere Elternteil erfährt die Tage, nie den Grund. Für vergangene Tage entscheidet das Sekretariat. Alle Lehrpersonen und das Büro sehen, wer heute fehlt und warum.
- **Wer ist da:** Lehrpersonen, Betreuung und Büro sehen auf einen Blick, wer jetzt an ihrem Standort ist: Kinder und Erwachsene nach Stufe, mit Zahlen, und wer gerade unterwegs ist. Andere Standorte, Tage und Tageszeiten lassen sich wählen. Für die Notfallmappe gibt es die Woche als PDF.
- **Check-in:** Auf derselben Seite hakt das Team einer Stufe ab, wer gekommen ist. Wer abgemeldet ist, hat ein «e». Alle sehen sofort, wer abgehakt hat. Fehlt am Schluss jemand ohne Meldung, erfahren es das Team, die Schulleitung und die Eltern, oder die Eltern erst, wenn jemand auf *Eltern jetzt informieren* drückt; das stellt die Schule pro Stufe ein. Ein Tipp auf einen Namen zeigt, wen man anruft und wer abholen darf. Eine Übersicht zählt pro Kind Absenzen und Verspätungen.
- **Module abhaken:** Im *Tagblatt* hakt die Lehrperson ihr Modul ab. Nur die Lehrpersonen des Moduls und der Coach erfahren, wer fehlt.
- **Absenzen der Woche:** Montag bis Freitag auf einen Blick, mit den Besuchen, nach Standort und Stufe.
- **Sammelplatz:** Mit *Notfall / Sammelplatz starten* beginnt eine Übung oder ein Ernstfall. Alle vom Standort werden sofort informiert und haken gemeinsam ab, wer da ist; zuoberst steht, wer noch fehlt. Das geht auch ohne Netz weiter, sogar wenn das Handy die Seite dazwischen geschlossen hat. Vergisst jemand das Beenden, erinnert Schulkern daran. Büro und Schulleitung sehen im Protokoll, wer wann abgehakt hat.
- **Ein Kind fehlt nach einem Alarm:** Für jedes fehlende Kind wird ein Fall eröffnet, mit Nummern, Polizei und den Antworten der Eltern. Die Schule stellt ein, ob das Sekretariat und der Coach es sofort erfahren und ob die Eltern warten, bis eine Schulleitung es entscheidet. Bis dahin erinnert Schulkern alle Schulleitungen immer wieder. Auf der Demo liegt eine beendete Übung bereit.
- **Mittag:** Die Schule stellt ein, von wann bis wann der Mittag dauert und wann der Schultag beginnt und endet. In der Wochenübersicht eines Kindes lässt sich der Mittag dazunehmen.
- **Einsatzplan:** Das Büro trägt ein, wer vom Team wann an welchem Standort und mit welcher Stufe arbeitet, auch für Personen ohne Login. Unter *Mein Einsatz* sieht jede Person ihre Woche und meldet andere Tage und Abwesenheiten, ohne Grund.
- **Besuche:** Wer zum Beispiel zum Schnuppern kommt, wird unter *Besuche* angemeldet. Das Team wird am Schultag vorher erinnert, und nach dem Tag wird der Name gelöscht.
- **Schulbus und Hort:** Die Schulleitung erfasst die Linien mit Haltestellen und Zeiten sowie die Hortgruppen mit Plätzen und Preisen. Das Büro trägt ein, welches Kind wann mitfährt; die Eltern und die Fahrerin oder der Fahrer erfahren es. Die Fahrt selbst mit der Liste im Bus und das Buchen im Hort kommen später.
- **Neue Bezugsperson und Sorgerecht:** Eine neue Person bekommt nur die Rechte, die man ihr gibt, auf Wunsch erst ab einem Datum. Eine Änderung gilt sofort, auch auf offenen Seiten.
- **Nicht übergeben an:** Das Büro trägt bei einem Kind ein, wem es nicht übergeben wird. Wer das Kind übergibt, sieht es rot, ohne Grund. Die Person steht auf keiner Telefonliste des Kindes, sieht keine Abmachliste mit ihm und nicht seine Zugangsdaten.
- **Schuljahr geändert:** Verschiebt die Schulleitung den ersten oder letzten Schultag, passen sich Einschreibungen, Halbtage und Mittagessen an.
- **Nächstes Schuljahr vorbereiten:** Die Schulleitung legt das nächste Schuljahr an, während das laufende weitergeht. Schulkern schlägt für jedes Kind Klasse, Stufe und Coach vor, und das Büro ändert einzelne Kinder oder viele zugleich. Eltern, Kinder und das übrige Team erfahren davon nichts. Die Freigabe mit der Mitteilung an die Familien kommt als Nächstes.
- **Formular der Familien:** Die Schulleitung stellt *Organisatorisches* für jede Stufe zusammen, auch mit eigenen Fragen. Die Eltern finden es ausgefüllt vor, korrigieren und bestätigen. Das Büro sieht alt und neu nebeneinander und übernimmt jede Angabe oder lehnt sie mit Begründung ab. Einmal im Jahr startet die Schulleitung die Prüfung mit einer Frist, das Programm erinnert von selbst, und eine Liste zeigt, wer noch offen ist. Wer lieber auf Papier ausfüllt, erhält das Formular als PDF, und das Büro trägt es ein.
- **Einwilligungen:** Die Schulleitung legt fest, was sie die Familien fragt (Fotos, Dorf am Mittag, Handy einziehen, eigene Fragen), auf welcher Stufe und ob das Kind selbst auch antwortet. Es gilt immer die vorsichtigere Antwort, und zwar sobald das Büro sie übernommen hat. Das Team sieht in der Liste *Was ist erlaubt* und beim Kind, was gilt, nie wer Nein gesagt hat.
- **Eigene Listen:** Das Team stellt unter *Personen* selbst Listen zusammen: jedes Kind mit Name und Klasse, dazu beliebige Angaben, die die Schule schon hat, und leere Spalten zum Abhaken. Eine Liste lässt sich filtern, sortieren, gruppieren, auszählen und als PDF drucken, auch nur mit den Zahlen und ohne Namen. Das Büro speichert Vorlagen für alle, jede Person ihre eigenen Listen. Wer eine Angabe nicht lesen darf, erfährt sie auch hier nicht.
- **Eltern fragen:** Eine eigene Liste kann eigene Felder haben, zum Beispiel «Anzahl Personen» pro Familie. Das Team füllt sie selbst aus oder fragt mit einem Klick die Eltern genau dieser Kinder. Die Eltern antworten in Schulkern bis zur Frist und sehen nur ihre eigenen Antworten. Die Frist lässt sich verschieben, wer noch nicht geantwortet hat, bekommt auf Klick eine Erinnerung, und die Liste lässt sich mit einzelnen Personen im Team teilen.
- **Ohne Netz:** Schon geöffnete Bereiche lassen sich weiter ansehen, und die Verbindung ist sofort wieder da, sobald das Gerät Netz hat. Abmelden geht auch ohne Netz.
- Feedback mit Screenshot direkt aus der App.

### Epochen: Module und Angebote (Lehrpersonen, Schulleitung)

- Module erfassen mit Beschreibung, Lernzielen und Wochenstunden (WS).
- *Meine Module* zeigt die selbst geschriebenen Module und die, die man in diesem Schuljahr unterrichtet, mit dem Weg zu jedem Angebot. In den Listen steht, von wem ein Modul ist und wer es unterrichtet.
- Regeln setzen, zum Beispiel Stufe oder Voraussetzung. Regeln warnen nur, sie blockieren nie.
- Angebote für eine Epoche mit Zeit, Raum, Lehrpersonen und Platzzahl erstellen, freigeben und in die nächste Epoche kopieren.
- **Epoche kopieren:** Wo die Schule es für eine Stufe erlaubt, kommen die Einschreibungen mit. Wer mitkommt und wer warum nicht, steht in einer Liste, die Lehrperson und Coach vor der Freigabe ändern können. Eine Epoche wird nur einmal kopiert, und die Kopie lässt sich rückgängig machen. Die Schulleitung bestimmt, wer Epochen vorbereitet.
- Ein freigegebenes Angebot bleibt änderbar: Wird Zeit, Raum oder Lehrperson geändert, werden alle Eingeschriebenen, ihre Eltern und Coaches automatisch informiert.
- Die Schulleitung sagt ein Angebot auch mit Eingeschriebenen ab; alle Betroffenen werden informiert, ein bestätigter Plan bleibt bestätigt.
- Wird die Platzzahl erhöht, rücken Wartende automatisch nach.
- Die Modulform lässt sich beim Angebot für diese eine Epoche ändern, auch mit Eingeschriebenen; das Modul ist die Vorlage.
- **Name der Blockzeit:** Die Schulleitung gibt der Modulform «Blockzeit» unter *Epochen* einen eigenen Namen; er steht dann auf allen Seiten, in den PDFs und in den Mitteilungen.
- **Spezialtage:** Für eine Projektwoche gilt ein eigener Plan mit eigenen Angeboten. Hat eine Lehrperson dann ein übliches Angebot für andere Kinder, bestimmt die Schuladministration, wer es vertritt oder dass es ausfällt. Was ausfällt, fällt aus, bis sie es zurücknimmt, auch wenn der Spezialtag verschoben oder gelöscht wird; die Ansicht *Team* des Tages zeigt es, und die Kinder und ihre Coaches erfahren beides.
- **Frei:** Die Seite *Angebote nach Zeitfenstern* zeigt Lehrpersonen und Büro in jedem Zeitfenster, wie viele Kinder dann nichts haben, mit Namen, Klasse und Coach, auf Wunsch nur für einen Coach.
- Die Schulleitung sieht den ganzen Katalog und kann Ausnahmen begründet freigeben.

### Epochen: Plan zusammenstellen (Schüler:innen, Eltern)

- Epochenplan und Suchliste, gut auch auf dem Handy.
- Einschreiben und Schnuppern. Bei begrenzten Plätzen entscheidet das Los, und wer keinen Platz bekommt, steht auf der Warteliste.
- Auslosung nach dem Ende der Einschreibung, nachvollziehbar und fair; wer nachrückt, wird informiert.
- Entfernen, solange die Einschreibung offen ist; wer es zurück will, schreibt sich neu ein.
- Eigene Module vorschlagen.
- **Nach dem Ende der Einschreibung** schreiben nur noch der Coach und die Schulleitung ein, und die Lehrperson in ihr eigenes Angebot; der Coach bekommt dann eine Mitteilung. Kind und Eltern lesen, an wen sie sich wenden.
- Eltern sehen *Meine Woche* ihres Kindes.
- **Wer einschreibt**, stellt die Schule pro Stufe ein: das Kind, auch seine Eltern oder nur der Coach. Schreibt nur der Coach ein, bekommt die Familie eine Mitteilung, wenn der Plan bestätigt ist.
- **Eigener Text in der Blockzeit:** Die Schüler:in schreibt für die Epoche oder für eine Woche, woran sie arbeitet; der Text steht im Epochenplan und auf dem Ausdruck.
- Die Seite *Angebote nach Zeitfenstern* zeigt, wo die Schüler:in eingeschrieben ist.

### Epochen: Coaching

- Coaches nehmen Einschreibungen mit Warnung an oder lehnen sie mit Kommentar ab.
- Sie entscheiden über Vorschläge für eigene Module.
- Sie schicken einen Plan mit Notiz zurück oder bestätigen ihn.
- **Ein bestätigter Plan ist verbindlich:** Die Schüler:in kann ihn nicht mehr selbst ändern. Wer etwas ändern möchte, spricht mit dem Coach. Der Coach kann den Plan zurückschicken oder für die Schüler:in ändern.
- Nach dem Ende der Einschreibung entfernt der Coach oder die Schuladministration ein Modul, mit Begründung; Schülerinnen, Schüler und Eltern lesen, mit wem sie sprechen. Ebenso schreibt nur die Lehrperson des Angebots oder die Schuladministration über das Maximum ein, und ein Angebot mit Eingeschriebenen sagt nur die Schuladministration ab.
- **Coaching-Termine:** Coaches tragen sie für ein Kind oder für mehrere ein. Die Schulleitung legt pro Zeitraster fest, in welchen Zeitfenstern sie liegen dürfen, auch mit eigenen Fenstern über Mittag, und wählt eine Farbe für den Epochenplan. Eine *Ausnahme* steht nur bei dem Kind, das sie betrifft, mit dem Grund.
- **Ziel in Wochenstunden:** Es gilt ab der gewählten Epoche für den Rest des Schuljahres. Hatte ein Kind im letzten Schuljahr eine eigene Vorgabe, erinnert Schulkern den Coach daran.

### Epochen: Abschlüsse, Rückmeldungen und Reflexion

- **Abschlussblatt:** Lehrpersonen tragen für alle Teilnehmenden den Abschluss und die Bewertung der Lernziele ein, auch mit eigenen Lernzielen für ein Kind. Wer noch etwas offen hat, wird erinnert; ist alles eingetragen, bekommen Kind und Coach eine Mitteilung, und der Coach informiert die Eltern.
- **Rückmeldung statt Abschlussblatt:** Die Schule stellt das pro Stufe ein. Die Rückmeldung hat einen allgemeinen Teil und persönliche Sätze; der Coach und die Lehrpersonen lesen sie, die Familie nicht.
- **Jahreszusammenfassung**, nur auf Stufen mit *Rückmeldung, im Jahresbericht*: Am Ende des Jahres fasst die Lehrperson ihre Rückmeldungen pro Angebot zusammen, und der Coach kann den Text anpassen.
- **Selbstreflexion** pro Woche und pro Epoche mit den Fragen der Schule, Zeiterfassung für eigene Module und persönliche Ziele.

### Epochen: Auswertungen und Statistiken

- **Epochen- und Jahresauswertung:** Wochenstunden (WS) und Module eines Kindes, abgeschlossen und offen, dazu die Summen pro Fach. Kind, Eltern, Coach und Lehrpersonen lesen sie, auch als PDF. Die Jahresauswertung zeigt die Epochen untereinander in den Farben der Schule. Das *Ziel* sehen Eltern nie; der Coach entscheidet pro Kind, ob es auf dem Ausdruck steht.
- **Statistik für Coaches:** eine Zeile pro Coachee, wer unter dem Ziel ist, eine Bemerkung des Coachs zur Auswertung und die ganze Gruppe als PDF. Die Einzelheiten öffnen sich direkt beim Kind.
- **Statistik der Schule** pro Schüler:in und pro Fach, gefiltert nach Standort, Stufe, Coach oder Klassenstufe, und die Schüler:innen einer Lehrperson im Schuljahr, auch als Datei.
- **Module, die nicht zählen**, zum Beispiel der Klassenrat, stehen auf keiner Auswertung und in keiner Summe. Die Schule kann pro Stufe einstellen, dass die Auswertung sie trotzdem aufführt.

### Epochen: Befragungen

- **Befragung Angebote:** Die Schulleitung öffnet sie am Ende einer Epoche; Kinder mit eigenem Zugang, sonst ihre Eltern, bewerten und kommentieren. Nach dem Schluss lesen Lehrpersonen die Ergebnisse ihrer Angebote, die Schulleitung alle.
- **Umfrage zum Coaching** mit fünf Aussagen; der Coach und die Schulleitung lesen das Ergebnis.
- Eine Antwort ist ohne Namen und ohne Zeit gespeichert. Das Formular sagt vorher, wer was liest und wann eine Antwort erkennbar sein kann.

### Epochen: Listen, Kalender und Ausdrucke

- Als PDF drucken: Kontrollblatt eines Angebots (aus seiner Teilnehmerliste), Epochenplan einer Schüler:in, Wochenübersicht des Coachs und Modulkatalog einer Epoche, jeweils A4 hochkant mit dem Zeichen der Schule.
- *Tagblatt*: Es zeigt pro Zeitfenster, wer wo ist, mit dem Schalter *nicht da* für das Sekretariat und für Lehrpersonen (für die Kinder ihres Standorts und ihrer Stufe, ihre Teilnehmenden und Coachees, auch wenn jemand anderes markiert hat); auch als PDF zum Drucken.
- Der Kalender einer Schüler:in oder Familie lässt sich als Datei laden oder auf dem Handy abonnieren. Das Büro holt den Kalender oder Abo-Link einer anderen Person unter *Personen → Kalender*.
- Jede Person wählt, ob sie Benachrichtigungen einzeln oder als tägliche Zusammenfassung bekommt.
- Der Modulkatalog lässt sich bei der Einrichtung mit einem Befehl auf dem Server aus einer Datei einlesen, zuerst als Probelauf.
- Module und Angebote lassen sich auf eine Stufe an einem Standort eingrenzen; vorgewählt ist die Stufe der eigenen Klasse.
- Die Schulleitung legt in den Einstellungen die Stufen der Schule selbst fest (zum Beispiel Unterstufe, Mittelstufe, Oberstufe mit ihren Klassenstufen, bei Bedarf mit eigenen Bezeichnungen, auf Wunsch mit einem Klick *1H* bis *11H*) und erstellt, benennt und archiviert Klassen selbst, auch ohne Import; eine umbenannte Klasse behält ihren Namen nach dem nächsten Import.
- Eigene Zeitraster pro Standort und Stufe: Jede Schüler:in sieht im Epochenplan das Raster ihres Standorts und ihrer Stufe und nur dessen Angebote. Pro Raster gibt es eigene Arten von Angeboten mit selbst gewählten Namen und Farben. Eine Schule ohne Standorte und Stufen merkt davon nichts.
- Coach und Schulleitung ändern die Stufe eines Kindes für das laufende Schuljahr von Hand; Coach, Büro und Schulleitung schalten für einzelne Kinder die Angebote einer anderen Stufe am selben Standort bis Ende Schuljahr frei.
- Mehrere Schüler:innen oder eine ganze Klasse lassen sich auf einmal einschreiben.
- Jede Lehrperson liest die Pläne aller Schüler:innen, die Teilnehmerlisten (mit Kontrollblatt als PDF) und die Einschreibungsübersicht, aber nur lesend: Ändern und einschreiben kann sie nur bei ihren Coachees, in ihren eigenen Angeboten und als Klassenlehrperson für ihre Klasse; ein anderes Kind in ein fremdes Angebot einschreiben kann sie nicht. Das Sekretariat liest nur den Katalog und die Einschreibungsübersicht; Absagen und Anlegen sind ihm verwehrt. Die Teilnehmerlisten und das Einschreiben im Namen eines Kindes bleiben ihm.
- Coaches sehen die Epochenpläne ihrer Coachees in allen Epochen aller Schuljahre; die Pläne früherer Schuljahre nur zum Ansehen. Alle Lehrpersonen sehen die schulischen Angaben aller Kinder, weil alle für alle Kinder verantwortlich sind; Gesundheitsangaben, Rechnungen und Sorgerecht bleiben geschützt.

### Mittagstisch (grösster Teil)

Auf der Demo ist dieser Teil eingeschaltet, mit erfundenen Abos, Abmeldungen, einer Pauschale pro Monat und einem Menüplan für diese und die nächste Woche. Die Wochentage trägt dort das Büro ein. Beim Menüplan fehlt noch eine Bezeichnung.

- **Abos:** Eltern melden ihr Kind pro Wochentag an, melden einzelne Tage ab oder an und sehen, was es kostet. Das Büro kann ein Abo ändern, einen Rabatt geben oder ein abgemeldetes Essen nicht verrechnen und schreibt den Grund dazu.
- **Wer die Wochentage einträgt:** Die Schule stellt ein, ob die Familien die Wochentage selbst wählen oder nur das Büro. Einzelne Tage melden die Eltern immer selbst ab oder an.
- **Verrechnung:** pro Mahlzeit, als Pauschale pro Monat nach der Anzahl Wochentage oder gar nicht in Schulkern. Bei der Pauschale ändern Absenzen, Ferien und einzelne Tage nichts am Betrag.
- **Personal:** Mitarbeitende essen an festen Wochentagen und melden einzelne Tage selbst ab. Wer im Einsatzplan abwesend ist, ist auch vom Mittagessen abgemeldet. Das geht auch für Personen ohne Login; ihr Essen geht auf eine Kostenstelle.
- **Mittagsliste:** Küche, Betreuung, Lehrpersonen und Büro sehen, wer isst, nach Stufe und mit Zahlen: die Woche, wie sie angemeldet ist, auch als PDF, oder einen Tag mit Absenzen, Abmeldungen und Besuchen. Wer über Mittag da ist und nicht angemeldet ist, steht unter *Eigenes Essen*.
- **Küche:** Die Küchenliste zeigt, wer isst, auch auf einem Tablet, das ohne Person angemeldet ist.
- **Buchhaltung:** Die Mittagessen eines Monats lassen sich als Datei herunterladen, jede Zeile genau einmal. Die Abos der bisherigen Liste werden einmal eingelesen.

### Kommunikation

Auf der Demo ist dieser Teil eingeschaltet.

- **Mitteilungen und Anlässe:** Lehrpersonen, Sekretariat und Schulleitung schreiben Briefe und laden zu Anlässen ein, auf Wunsch mit Anmeldung. Eine Lehrperson erreicht ihre Klasse, ihre Coachees oder einen Teil dieser Kinder, das Büro auch die ganze Schule. Sie sehen, welche Haushalte gelesen haben, und erinnern die anderen.
- **Nachrichten:** Eltern und Schule schreiben einander zu einem Kind, auch mit Dateien. Am Abend und in der Nacht wartet eine Nachricht bis zum Ende der Ruhezeit der Lehrperson. Das Büro und die Finanzen antworten gemeinsam.
- **Abwesend:** Eine Lehrperson trägt ein, wer in dieser Zeit für sie liest und antwortet; die Familien bekommen eine automatische Antwort.
- **Kalender des Kindes:** als Liste, Woche und Monat, mit Halbtagen, Modulen, Mittagessen, Anlässen, Gesprächen und Ferien; die gleichen Einträge kommen in den abonnierten Kalender.
- **Mitteilungen aufs Handy (Push):** jede Person schaltet sie pro Gerät ein; sie nennen nie einen Namen. Auf der Demo gibt es sie nicht.
- **Elterngespräche:** Eltern buchen einen Termin, für Geschwister nacheinander, getrennte Eltern auf Wunsch der Schule je einen eigenen.
- **Einwilligungen:** Eltern entscheiden, wer Fotos ihres Kindes sehen darf, und beantworten Einwilligungen zu Anlässen. Ein Nein genügt. Das Büro trägt Einwilligungen auf Papier ein.

### Gesundheit und Notfall

Auf der Demo ist dieser Teil eingeschaltet.

- **Gesundheitsdaten:** Eltern willigen ein und tragen Allergien, einen Notfallhinweis und die Notfallkontakte ein. Die Angaben sind verschlüsselt.
- **Notfallkarte:** Klassenlehrperson und Coach öffnen sie mit dem zweiten Faktor, im Notfall jede Lehrperson im Dienst ohne; die Eltern erfahren es.
- **Zugriffsprotokoll:** Die Datenschutzstelle sieht, wer wann welche Angabe gelesen oder geändert hat, nie den Inhalt.

### Jahresbericht

Auf der Demo ist dieser Teil eingeschaltet.

- **Vorlage der Schule:** Die Schulleitung stellt pro Stufe und Standort eine Vorlage zusammen, mit Abschnitten, Sätzen zur Auswahl und freien Texten.
- **Bericht schreiben:** Coach und Team schreiben gemeinsam am Bericht eines Kindes.
- **Module und Angebote im Bericht:** Die Lehrpersonen eines Fachs schreiben im gleichen Feld, und der erste Satz steht schon da. Ein Angebot wird einmal für alle Kinder beschrieben; die Rückmeldungen aus den Epochen sind der Entwurf für die persönlichen Sätze. Unter *Berichte*, *Noch offen* findet jede Lehrperson, was sie noch schreiben muss.
- **Bericht als Fliesstext:** Eine Stufe kann ihre Berichte auch als einen einzigen Text schreiben. Daneben stehen die Textvorschläge der Schule, die sich mit einem Klick einfügen lassen, und die Rückmeldungen der Angebote; was der Coach einfügt, gilt als eingebaut, und von Hand abhaken kann er sie auch.
- **Bericht nach Fächern:** Für jedes Fach, in dem ein Kind Module besucht hat, entsteht von selbst ein Feld. Dazu kommen die Selbstmodule, eigene Felder für ein einzelnes Kind und als Beilage die Modulübersicht oder die ganze Jahresauswertung, wie es die Schule wählt.
- **Fertigstellen und lesen:** Der Coach prüft die Vorschau und stellt den Bericht fertig; danach ändert ihn nichts mehr, eine Korrektur ist eine neue Version. Auf Wunsch zieht sie die frühere zurück: Dann liest die Familie nur noch die neue. Die Eltern lesen ihn ab dem Tag, den die Schule festlegt, unter *Dokumente*, auch als PDF. Das Büro druckt alle fertigen Berichte eines Standorts auf einmal.
- **Schluss mit Unterschrift:** Die Schulleitung wählt pro Vorlage, ob sie, der Coach oder niemand unterschreibt, und setzt das Datum. Das Bild der Unterschrift legt jede Person selber in ihrem Konto ab; ohne Bild bleibt Platz für die Unterschrift von Hand.
- **Noch offen und Fahrplan:** Jede Person findet unter *Berichte*, *Noch offen*, was sie noch schreiben muss, auch die Betreuung. Der Coach sieht pro Kind, was fehlt und von wem, und kann einmal am Tag erinnern. Die Schulleitung setzt die Fristen der vier Etappen; wer noch etwas offen hat, wird vor der Frist einmal erinnert.
- **Gegenlesen:** Der Coach gibt den Bericht einer zweiten Person. Sie korrigiert kleine Fehler direkt und schreibt Grösseres als Bemerkung, die nie im Bericht steht; der Coach entscheidet. Wer gegengelesen hat, kann weiterlesen, bis der Coach am Bericht weiterarbeitet. Coach und Schulleitung sehen die Bemerkungen auch neben dem fertigen Bericht.
- **Übersicht:** Die Schulleitung sieht, wie viele Berichte in welcher Etappe sind, was fehlt und welches Kind keinen Coach hat.
- **Nächstes Schuljahr:** Die Vorlage lässt sich vom letzten Jahr übernehmen, mit den Fristen auf demselben Wochentag. Ihre Standardtexte stehen erst in den Berichten, wenn die Schulleitung sie geprüft hat.

## Notfallliste

- **Wichtige Infos:** Auf der Seite des Kindes steht einmal, worauf das Team im Notfall achten muss. Sekretariat, Schulleitung und Coach ändern den Text. Eltern melden eine Änderung unter *Gesundheit und Notfall*; sie gilt, sobald das Sekretariat sie bestätigt hat.
- **Liste zum Aufhängen:** Unter *Personen* › *Notfallliste* stehen die Bezugspersonen aus der Telefonliste und die wichtigen Infos, gefiltert nach Standort, Stufe und Klasse. *PDF zum Aufhängen* hat das Druckdatum und unten die Notrufnummern. Der Text steht nur mit Zustimmung der Eltern auf der Liste, sonst «im Sekretariat nachfragen».
- **Nicht mehr aktuell:** Ändert sich nach dem Druck etwas auf der Liste, steht es auf der Übersicht des Sekretariats, bis neu gedruckt ist.

## Zugangsdaten der Kinder

- **Passwörter Übersicht:** Unter *Zugangsdaten* stehen Benutzernamen und Passwörter der Kinder für die Dienste der Schule. Ein Passwort erscheint erst beim Aufdecken und ist nach einer Minute wieder verdeckt. Lehrpersonen sehen die Kinder, die sie in der laufenden Epoche unterrichten, und ihre Coachees.
- **Eintragen und Zettel:** Coach und Sekretariat tragen eine ganze Klasse in einem Zug ein. Das Sekretariat druckt Zettel für ein Kind oder eine Klasse.
- **Für Kinder und Eltern:** Das Kind und die Eltern mit Sorgerecht schauen die eigenen Zugangsdaten zuhause nach.
- **Dienste und Protokoll:** Die Schulleitung führt die Liste der Dienste und sieht, wer wann welche Zugangsdaten angesehen hat.

Bitte auf der Demo nur erfundene Passwörter eintragen, sie ist öffentlich.

## Termine des Schuljahres und offizielle Klasse

Unter *Termine* stehen alle Termine des Schuljahres, mit Ferien und schulfreien Tagen. Die Schulleitung erfasst jeden Termin nur einmal und wählt, für welche Standorte und Stufen er gilt und ob er für Team und Eltern ist oder nur für das Team. Die Terminarten legt die Schule selber fest. Familien sehen die Termine ihrer Kinder, das Team die der Standorte und Stufen, an denen es arbeitet (bei der Person unter *Arbeitet an*; ist dort nichts eingetragen, sieht sie alle). Den Kalender kann man im Handy abonnieren.

Wird ein Termin verschoben oder abgesagt, erhalten alle, für die er gilt, eine Mitteilung mit dem alten und dem neuen Datum, und beim Termin steht «verschoben vom». War das Datum nur falsch getippt, nimmt die Schulleitung das Häkchen *Termin verschieben* weg, dann erfährt niemand davon. Ein neuer Termin meldet sich bei allen Betroffenen, sobald die Termine des Schuljahres freigegeben sind. Für das nächste Schuljahr lassen sich alle Termine auf einmal kopieren, auf den gleichen Wochentag. Die Kopien sind Entwürfe, bis die Schulleitung sie freigibt. Die Ferien lassen sich aus einer ics-Datei einlesen, zum Beispiel aus dem Ferienkalender des Kantons. Die Vorschau zeigt, was neu ist, was sich geändert hat und was die Schule selbst bearbeitet hat. Übernommene Ferien sind Entwürfe und gelten erst nach der Freigabe.

Unter *Brief mit den Terminen* zeigt *Brief ansehen* den Brief für eine Familie oder für einen Standort und eine Stufe, mit einem Begleittext, den die Schulleitung einmal pro Schuljahr schreibt, und druckt ihn als PDF. Ein Haushalt bekommt einen Brief für alle Kinder, und bei jedem Termin steht, für welches Kind er gilt. Leben die Eltern getrennt, bekommt jede Seite einen eigenen Brief mit den Kindern, über die sie lesen darf. Auf derselben Seite haken Schulleitung und Sekretariat ab, welche Familie den Brief schon hat.

Beim Kind sieht die Schulleitung neben der Klasse der Schule die offizielle Klasse laut Kanton, zum Beispiel «5H (offiziell 6H)». Niemand sonst sieht sie. Die tatsächliche Klasse ändern Schulleitung und Sekretariat mit *Klasse ändern*; Familie, Coach und Klassenlehrpersonen erhalten eine Mitteilung, und der nächste Import lässt sie stehen. Stichtag und Alter stehen in den Einstellungen unter *Einschulung laut Kanton*.

## Wochenplan

Der Wochenplan zeigt die persönlichen Aufgaben eines Kindes, meistens von einem Coaching zum nächsten. Er ist nicht der Epochenplan mit den gewählten Modulen. Die Schulleitung schaltet ihn unter *Wochenplan*, *Einstellungen* für jede Stufe ein und legt fest, mit welchen Bereichen ein neuer Plan beginnt.

Der Coach beginnt mit der Vorlage oder übernimmt den letzten Plan. Was nicht erledigt ist, schlägt Schulkern vor, auch aus älteren Plänen, bis der Coach entscheidet: übernehmen oder weglassen. Eine Aufgabe kann Schritte, ein Lernziel, Material und einen Link haben und mehreren Kindern auf einmal gegeben werden. Kind, Eltern und Team sehen den Plan erst nach *Freigeben*; eine Mitteilung gibt es nicht. Das Kind hakt ab, fügt eigene Aufgaben hinzu und schreibt einen Rückblick. Ist er sehr persönlich, blendet der Coach ihn aus: Dann sehen ihn nur Kind, Coach und Schulleitung. Bei Kindern ohne eigenen Zugang hakt der Coach ab.

In der Übersicht sieht der Coach, für welche Coachees der Plan dieser Woche noch fehlt. Lehrpersonen und Betreuung sehen die freigegebenen Pläne der Standorte und Stufen, an denen sie arbeiten (bei der Person unter *Arbeitet an*). Auf der Demo ist der Wochenplan für die Mittelstufe eingeschaltet.

Eine Aufgabe kann ein Bild haben, aus der Sammlung der Schule oder vom Coach, und eine kleine Tabelle zum Ausfüllen. *Drucken* gibt es gross (eine Woche pro Seite, mit Bildern) und kompakt (zwei Wochen pro Seite), auch leer, mit oder ohne Rückblick und für mehrere Kinder auf einmal. Ein ausgeblendeter Rückblick wird nie gedruckt. Eltern laden alle Pläne ihres Kindes als PDF herunter. Ein Jahr nach dem Austritt löscht Schulkern die Wochenpläne; die Schulleitung kann eine andere Zeit einstellen.

## Was als Nächstes kommt

Die erste Testversion mit den Epochen ist damit vollständig, und die Demo hat die Grösse einer echten Schule: Vergangene Epochen haben bestätigte Pläne, Abschlüsse und Rückmeldungen. Als Nächstes kommen die Lernberichte und Förderangaben, danach die Fahrten mit dem Bus und das Buchen im Hort, die Löhne und die Rechnungen.

### Weitere Funktionen der Grundlagen

Diese kleineren Funktionen werden nach Absprache eingeschoben:

- **Abo- und Fahrausweise:** Sekretariat und Familien erfassen Ausweise, die Klassenlehrperson druckt die Liste für einen Ausflugstag.
- **Schularzt und Schulzahnarzt:** Das Sekretariat plant die Kontrollen pro Klasse und hakt ab; gespeichert werden nur Stand und Datum. Die Familien werden neutral informiert.
- **Serienbriefe:** Briefe an eine gefilterte Gruppe von Haushalten oder an Mitarbeitende, Vorschau, Versand per Mail oder als zweiseitiges Druck-PDF.
- **Klassenliste drucken:** nach Klassen gruppiert, mit Coach und Zwischensummen pro Stufe.
- **Weitere Anmeldeadressen** und verknüpfte Google- oder Microsoft-Konten.

### Die Phasen danach

1. **Phase 3, Rechnungen und Verpflegung:** Schulgeld mit Aufteilung auf mehrere Zahlende, QR-Rechnungen, Abgleich mit dem Bankkonto, Mahnungen, Gutschriften, Bescheinigung der Betreuungskosten; vom Mittagstisch noch der Menüplan mit den Essen für Mitarbeitende und Gäste. Abos, einzelne Tage und das Küchentablet sind gebaut.
2. **Phase 5, weitere Anmeldung:** Klassenliste jede Nacht automatisch von einer Adresse der Schule abholen statt hochladen.
3. **Phase 6, Absenzen, Bus, Betreuung und Berichte:** Lernberichte, Förderangaben, eine Absenz meldet das Kind in einem Schritt auch bei Küche, Bus und Betreuung ab; Stellvertretungen bei Krankheit.
4. **Phase 7, Sicherheit:** Anwesenheitskontrolle, Alarm wenn ein Kind fehlt, spätes Kommen und frühes Abholen, Urlaubsgesuche, Notfallmeldung, Evakuation mit Zählung, Ausflugsmodus, Abholberechtigungen.
5. **Phase 8, Kommunikation:** es fehlen noch die Helferdienste.
6. **Phase 9, Aufnahme und Austritt:** Anfragen, Schnuppertage, Warteliste und digitale Anmeldung neuer Kinder; Adress- und Sorgerechtsänderungen; Austritt während des Jahres.
7. **Phase 10, Datenschutz:** Auskunft und Löschung, Aufbewahrungsfristen, Microsoft 365 für die Oberstufe (nur mit Einwilligung).
8. **Phase 11, Version 1.0:** vollständiger Datenimport zum Start, Wechsel ins neue Schuljahr, Schülerlisten auf Anfrage, Ablauf bei Störungen.

Die Phasen 5 bis 10 folgen in dieser Reihenfolge; auf Wunsch der Schule kann sie sich noch ändern. Eine Phase 4 gibt es nicht.

**Löhne** sind bis auf Weiteres nicht Teil von Schulkern (Entscheid vom 28.12.2026). Zuerst wird geprüft, ob es schon ein Lohnprogramm gibt, das passt; bis dahin bleiben die Löhne im heutigen Programm. Schulkern speichert vom Team keine Löhne, keine Bankkonten und keine AHV-Nummern. Geplant sind eine Personalnummer, die sich nie ändert, und die Datei «Adressen des Teams» für das Lohnprogramm.
