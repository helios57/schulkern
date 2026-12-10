# Offene Fragen

Hier stehen alle Fragen, die beim Bau von Schulkern noch offen sind, an einem Ort. So lassen sie sich in einem Durchgang beantworten. Zu jeder Frage steht ein Vorschlag: Ein einfaches «ja» genügt als Antwort. Bis eine Antwort da ist, bauen wir nach dem Vorschlag weiter. Was Schulkern heute kann, steht in [STAND.md](STAND.md).

## So antwortest du

- **In der Demo:** Über den Knopf *Feedback* unten am Bildschirmrand auf [schulkern.ch](https://schulkern.ch). Nenne die Nummer der Frage, zum Beispiel «Frage 6: ja».
- **Per E-Mail an Luc**, ebenfalls mit der Nummer der Frage.
- **Mit einem eigenen Agenten:** Er ändert diese Datei und reicht die Änderung als Pull Request ein.

Eine beantwortete Frage verschwindet aus dieser Datei. Die Antwort wird mit Datum als Entscheid festgehalten (in den Entscheiden oder den Anforderungen) und im [CHANGELOG](../CHANGELOG.md) vermerkt. Jede Frage behält ihre Nummer; eine Nummer wird nie zweimal vergeben.

## Fragen an die Schule

Diese Fragen beantwortet die Schulleitung.

### 3. 13. Monatslohn in einem angebrochenen Jahr

Wer nicht das ganze Jahr angestellt ist, zum Beispiel bei Eintritt im August, bekommt nur einen Teil des 13. Monatslohns.

Wird der 13. Monatslohn in einem angebrochenen Jahr nach den Monaten der Anstellung berechnet (bei Eintritt im August also 5 von 12 Teilen)?

Bis zur Antwort gilt: ja, nach Monaten der Anstellung.

<small>`REQ-CUST-PAY-001`, ADR-28, Phase 4</small>

### 6. Farbe der Art oder Farbe des Fachs

Jedes Fach kann eine Farbe haben, und neu kann auch jede Art eines Angebots eine Farbe haben (zum Beispiel ein Treffpunkt oder die Blockzeit). Ein Angebot kann aber nur in einer Farbe erscheinen.

Soll ein Angebot in der Farbe seiner Art erscheinen, wenn die Art eine Farbe hat, und sonst in der Farbe seines Fachs?

Bis zur Antwort gilt: ja, die Farbe der Art geht vor.

<small>`REQ-CUST-ACAD-039`, Slice 2D.11</small>

### 7. Angebote anderer Standorte und Stufen im Wochenplaner

Mit eigenen Zeitrastern pro Standort und Stufe sieht jede Schüler:in im Wochenplaner das Raster ihres Standorts und ihrer Stufe. Angebote, die in einem anderen Raster liegen, lassen sich nach ihren echten Zeiten trotzdem einordnen.

Sollen Schüler:innen im Wochenplaner und in der Suche die freigegebenen Angebote aller Standorte und Stufen sehen, die Angebote anderer Raster eingeordnet nach ihren echten Zeiten?

Bis zur Antwort gilt: ja, alle Angebote sind sichtbar.

<small>`REQ-CUST-ACAD-038`, Slice 2D.10</small>

### 8. Stufen über die Klassenstufe festlegen

Ein Zeitraster gilt für einen Standort und für eine Stufe, zum Beispiel die Mittelstufe. Welches Raster eine Schüler:in hat, ergibt sich dann aus dem Standort ihrer Klasse und ihrer Klassenstufe.

Ist es richtig, die Stufe eines Zeitrasters als Bereich von Klassenstufen festzulegen (zum Beispiel 3. bis 6. Klasse für die Mittelstufe)?

Bis zur Antwort gilt: ja.

<small>`REQ-CUST-ACAD-038`, Slice 2D.10</small>

### 9. Erreichte Stufe und fehlende Abgabe auf dem Abschlussblatt

Im bisherigen System kann ein Abschlussblatt zusätzlich eine erreichte Stufe (drei Stufen) und den Vermerk festhalten, dass eine Abgabe noch fehlt. Das Abschlussblatt in Schulkern hält heute fest: abgeschlossen oder nicht, Prozente, zweiter Versuch, Bewertung der Lernziele und einen Kommentar.

Sollen auf dem Abschlussblatt auch die erreichte Stufe und der Vermerk «Abgabe fehlt» erfasst werden können?

Bis zur Antwort gilt: Beides wird noch nicht gebaut; die Abschlussblätter folgen mit dem Meilenstein 2F.

<small>`REQ-CUST-ACAD-018`, ADR-27, Meilenstein 2F</small>

## Fragen an Luc

### 2. Anmeldung mit Microsoft und Google auf der Testinstanz

Die Anmeldung mit einem Microsoft- oder Google-Konto ist gebaut und getestet. Auf der Testinstanz funktioniert sie erst, wenn Schulkern bei Microsoft und Google angemeldet ist.

Registriert Luc Schulkern bei Microsoft und Google, damit die Anmeldung mit diesen Konten auf der Testinstanz funktioniert?

Bis zur Antwort gilt: Auf der Testinstanz meldet man sich mit Anmeldelink oder Passwort an.

<small>Slice 1C.4, ADR-25</small>

### 5. Serienbriefe vor den Umfragen

Die Umfragen schicken ihre Hinweise über die Serienbriefe. Die Serienbriefe und die übrigen kleineren Funktionen der Grundlagen warten aber, bis Luc sie freigibt.

Werden die Serienbriefe (Slice 1D.4) vor den Umfragen (Meilenstein 2H) gebaut?

Bis zur Antwort gilt: Die Epochen werden bis Meilenstein 2G gebaut; danach wartet Phase 3 auf diese Antwort.

<small>Slice 1D.4, Meilenstein 2H</small>

### 10. Alte Datenbanken in die Importdateien umwandeln

Die Schule hat am 8. Dezember 2026 den Zugang zu ihren bisherigen Datenbanken und deren Feldlisten geliefert. Schulkern liest beim Wechsel feste CSV-Dateien ein: die Klassenlisten, die zwei Dateien des Modulkatalogs und die Lohnangaben des Personals. Echte Feldnamen und Daten der Schule gehören nicht ins öffentliche Repository.

Werden die alten Datenbanken beim Wechsel einmalig ausserhalb des Repositorys, auf einer Kopie bei der Schule, in diese CSV-Dateien umgewandelt, statt dass Schulkern die alten Formate selbst liest?

Bis zur Antwort gilt: ja; die Umwandlung wird mit dem Datenimport zum Start geplant (Phase 11).

<small>`REQ-TECH-SYS-011`, `REQ-CUST-ACAD-022`, ADR-24, ADR-28, Phase 11</small>
