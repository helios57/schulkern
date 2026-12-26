package i18n

// The texts of the rounds of conferences (feature comm, slice 9B.40): the notices, which address the families formally and the staff as everywhere, and the printed list.
const (
	// The notices take {student}, {when}, {teacher}, {round}, {day}, {until} and {n}. The text of the reminder is the start value of the school's own.
	NoticeConferenceInvited      Key = "notice.conference.invited"
	NoticeConferenceInvitedFree  Key = "notice.conference.invited_free"
	NoticeConferenceReminderAll  Key = "notice.conference.reminder"
	NoticeConferenceReminderFree Key = "notice.conference.reminder_free"
	NoticeConferenceAssigning    Key = "notice.conference.assigning"
	NoticeConferenceAssigned     Key = "notice.conference.assigned"
	NoticeConferenceConfirmed    Key = "notice.conference.confirmed"
	NoticeConferenceWithout      Key = "notice.conference.without"
	NoticeConferenceAgain        Key = "notice.conference.again"
	NoticeConferenceDeclined     Key = "notice.conference.declined"
	NoticeConferenceOther        Key = "notice.conference.other"
	NoticeConferenceNone         Key = "notice.conference.none"
	NoticeConferenceUnplaced     Key = "notice.conference.unplaced"
	NoticeConferenceGone         Key = "notice.conference.gone"
	NoticeConferenceUnstaffed    Key = "notice.conference.unstaffed"
	NoticeConferenceRoundNew     Key = "notice.conference.round_new"
	NoticeConferenceRoundOpen    Key = "notice.conference.round_open"
	NoticeConferenceRoundSettled Key = "notice.conference.round_settled"
	NoticeConferenceNotes        Key = "notice.conference.notes"
	ConferencePDFFile            Key = "conference.pdf.file"
	ConferencePDFTime            Key = "conference.pdf.time"
	ConferencePDFChild           Key = "conference.pdf.child"
	ConferencePDFParents         Key = "conference.pdf.parents"
	ConferencePDFTeam            Key = "conference.pdf.team"
	ConferencePDFStatus          Key = "conference.pdf.status"
	ConferencePDFNote            Key = "conference.pdf.note"
	ConferencePDFByTeam          Key = "conference.pdf.by_team"
	ConferencePDFByPerson        Key = "conference.pdf.by_person"
	ConferenceReady              Key = "conference.status.ready"
	ConferenceBooked             Key = "conference.status.booked"
	ConferenceAssigned           Key = "conference.status.assigned"
	ConferenceOther              Key = "conference.status.other"
	ConferenceNone               Key = "conference.status.none"
	ConferenceOpen               Key = "conference.status.open"
	ConferenceNotRegistered      Key = "conference.status.not_registered"
	ConferenceNotInvited         Key = "conference.status.not_invited"
)

func conferenceCatalog() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeConferenceInvited:      "{round} für {student} am {day}: Bitte tragen Sie sich bis am {until} ein.",
			NoticeConferenceInvitedFree:  "{round} für {student} am {day}: Falls Sie ein Gespräch wünschen, tragen Sie sich bitte bis am {until} ein. Ohne Anmeldung findet kein Gespräch statt.",
			NoticeConferenceReminderAll:  "Bitte tragen Sie sich bis am {until} für das Elterngespräch von {student} ein.",
			NoticeConferenceReminderFree: "Falls Sie ein Elterngespräch für {student} wünschen, tragen Sie sich bitte bis am {until} ein. Ohne Anmeldung findet kein Gespräch statt.",
			NoticeConferenceAssigning:    "Sonst teilen wir Ihnen einen Termin zu.",
			NoticeConferenceAssigned:     "Gespräch zu {student} am {when} mit {teacher}: Schulkern hat diesen Termin zugeteilt.",
			NoticeConferenceConfirmed:    "Gespräch zu {student} am {when} mit {teacher}: Der Termin steht fest.",
			NoticeConferenceWithout:      "Gespräch zu {student} am {when}: findet neu ohne dich statt.",
			NoticeConferenceAgain:        "Gespräch zu {student} am {when}: Das Gesprächsteam ist dann nicht da. Bitte wählen Sie bis am {until} einen neuen Termin.",
			NoticeConferenceDeclined:     "Elterngespräch von {student}: Ein anderer Termin ist leider nicht möglich. Bitte wählen Sie bis am {until} einen freien Zeitslot.",
			NoticeConferenceOther:        "Elterngespräch von {student}: Die Familie möchte wenn möglich einen anderen Termin.",
			NoticeConferenceNone:         "Elterngespräch von {student}: Die Familie möchte kein Gespräch.",
			NoticeConferenceUnplaced:     "{round}: Für {n} Gespräche fand Schulkern keine freie Zeit.",
			NoticeConferenceGone:         "Dein Gespräch am {when} findet nicht statt: Das Kind hat die Schule verlassen.",
			NoticeConferenceUnstaffed:    "{round}: {team} ist nicht mehr da. Für {n} Gespräche braucht es ein neues Gesprächsteam.",
			NoticeConferenceRoundNew:     "{round} am {day}: Bitte Gesprächsteams prüfen und Zeiten sperren, in denen du nicht da bist.",
			NoticeConferenceRoundOpen:    "{round} am {day}: Die Zeitslots sind offen, die Eltern sind eingeladen.",
			NoticeConferenceRoundSettled: "{round} am {day}: Die Frist ist vorbei, die Termine stehen fest.",
			NoticeConferenceNotes:        "Gespräch zu {student} vom {when}: Die Schule hat Notizen mit Ihnen geteilt.",
			ConferencePDFFile:            "elterngespraeche",
			ConferencePDFTime:            "Zeit",
			ConferencePDFChild:           "Kind",
			ConferencePDFParents:         "Bezugspersonen",
			ConferencePDFTeam:            "Gesprächsteam",
			ConferencePDFStatus:          "Status",
			ConferencePDFNote:            "Bemerkung der Eltern",
			ConferencePDFByTeam:          "nach Gesprächsteam",
			ConferencePDFByPerson:        "pro Person",
			ConferenceReady:              "noch nicht eingeladen",
			ConferenceBooked:             "eingetragen",
			ConferenceAssigned:           "von Schulkern eingeteilt",
			ConferenceOther:              "möchte anderen Termin",
			ConferenceNone:               "kein Gespräch",
			ConferenceOpen:               "noch offen",
			ConferenceNotRegistered:      "nicht angemeldet",
			ConferenceNotInvited:         "nicht eingeladen",
		},
		FrCH: {
			NoticeConferenceInvited:      "{round} pour {student} le {day} : veuillez choisir un rendez-vous jusqu'au {until}.",
			NoticeConferenceInvitedFree:  "{round} pour {student} le {day} : si vous souhaitez un entretien, veuillez vous inscrire jusqu'au {until}. Sans inscription, il n'y a pas d'entretien.",
			NoticeConferenceReminderAll:  "Veuillez vous inscrire jusqu'au {until} pour l'entretien au sujet de {student}.",
			NoticeConferenceReminderFree: "Si vous souhaitez un entretien au sujet de {student}, veuillez vous inscrire jusqu'au {until}. Sans inscription, il n'y a pas d'entretien.",
			NoticeConferenceAssigning:    "Sinon, nous vous attribuerons un rendez-vous.",
			NoticeConferenceAssigned:     "Entretien pour {student} le {when} avec {teacher} : Schulkern a attribué ce rendez-vous.",
			NoticeConferenceConfirmed:    "Entretien pour {student} le {when} avec {teacher} : le rendez-vous est fixé.",
			NoticeConferenceWithout:      "Entretien pour {student} le {when} : il a désormais lieu sans toi.",
			NoticeConferenceAgain:        "Entretien pour {student} le {when} : l'équipe n'est pas là à ce moment. Veuillez choisir un nouveau rendez-vous jusqu'au {until}.",
			NoticeConferenceDeclined:     "Entretien pour {student} : une autre date n'est malheureusement pas possible. Veuillez choisir un horaire libre jusqu'au {until}.",
			NoticeConferenceOther:        "Entretien pour {student} : la famille souhaite si possible une autre date.",
			NoticeConferenceNone:         "Entretien pour {student} : la famille ne souhaite pas d'entretien.",
			NoticeConferenceUnplaced:     "{round} : pour {n} entretiens, Schulkern n'a trouvé aucun horaire libre.",
			NoticeConferenceGone:         "Ton entretien du {when} n'a pas lieu : l'enfant a quitté l'école.",
			NoticeConferenceUnstaffed:    "{round} : {team} n'est plus là. Il faut une nouvelle équipe pour {n} entretiens.",
			NoticeConferenceRoundNew:     "{round} le {day} : merci de vérifier les équipes et de bloquer les heures où tu n'es pas là.",
			NoticeConferenceRoundOpen:    "{round} le {day} : les horaires sont ouverts, les parents sont invités.",
			NoticeConferenceRoundSettled: "{round} le {day} : le délai est passé, les rendez-vous sont fixés.",
			NoticeConferenceNotes:        "Entretien au sujet de {student} du {when} : l'école a partagé des notes avec vous.",
			ConferencePDFFile:            "entretiens",
			ConferencePDFTime:            "Heure",
			ConferencePDFChild:           "Enfant",
			ConferencePDFParents:         "Personnes de référence",
			ConferencePDFTeam:            "Équipe",
			ConferencePDFStatus:          "Statut",
			ConferencePDFNote:            "Remarque des parents",
			ConferencePDFByTeam:          "par équipe",
			ConferencePDFByPerson:        "par personne",
			ConferenceReady:              "pas encore invité",
			ConferenceBooked:             "inscrit",
			ConferenceAssigned:           "attribué par Schulkern",
			ConferenceOther:              "souhaite une autre date",
			ConferenceNone:               "pas d'entretien",
			ConferenceOpen:               "encore ouvert",
			ConferenceNotRegistered:      "pas inscrit",
			ConferenceNotInvited:         "non invité",
		},
		ItCH: {
			NoticeConferenceInvited:      "{round} per {student} il {day}: la preghiamo di scegliere un appuntamento entro il {until}.",
			NoticeConferenceInvitedFree:  "{round} per {student} il {day}: se desidera un colloquio, la preghiamo di iscriversi entro il {until}. Senza iscrizione il colloquio non ha luogo.",
			NoticeConferenceReminderAll:  "La preghiamo di iscriversi entro il {until} per il colloquio su {student}.",
			NoticeConferenceReminderFree: "Se desidera un colloquio su {student}, la preghiamo di iscriversi entro il {until}. Senza iscrizione il colloquio non ha luogo.",
			NoticeConferenceAssigning:    "Altrimenti le assegneremo un appuntamento.",
			NoticeConferenceAssigned:     "Colloquio per {student} il {when} con {teacher}: Schulkern ha assegnato questo appuntamento.",
			NoticeConferenceConfirmed:    "Colloquio per {student} il {when} con {teacher}: l'appuntamento è fissato.",
			NoticeConferenceWithout:      "Colloquio per {student} il {when}: ora ha luogo senza di te.",
			NoticeConferenceAgain:        "Colloquio per {student} il {when}: il team non è presente in quel momento. La preghiamo di scegliere un nuovo appuntamento entro il {until}.",
			NoticeConferenceDeclined:     "Colloquio per {student}: purtroppo un'altra data non è possibile. La preghiamo di scegliere un orario libero entro il {until}.",
			NoticeConferenceOther:        "Colloquio per {student}: la famiglia desidera se possibile un'altra data.",
			NoticeConferenceNone:         "Colloquio per {student}: la famiglia non desidera un colloquio.",
			NoticeConferenceUnplaced:     "{round}: per {n} colloqui Schulkern non ha trovato un orario libero.",
			NoticeConferenceGone:         "Il tuo colloquio del {when} non ha luogo: il bambino ha lasciato la scuola.",
			NoticeConferenceUnstaffed:    "{round}: {team} non lavora più qui. Per {n} colloqui serve un nuovo team.",
			NoticeConferenceRoundNew:     "{round} il {day}: controlla i team e blocca gli orari in cui non ci sei.",
			NoticeConferenceRoundOpen:    "{round} il {day}: gli orari sono aperti, i genitori sono invitati.",
			NoticeConferenceRoundSettled: "{round} il {day}: il termine è scaduto, gli appuntamenti sono fissati.",
			NoticeConferenceNotes:        "Colloquio su {student} del {when}: la scuola ha condiviso degli appunti con Lei.",
			ConferencePDFFile:            "colloqui",
			ConferencePDFTime:            "Ora",
			ConferencePDFChild:           "Bambino",
			ConferencePDFParents:         "Persone di riferimento",
			ConferencePDFTeam:            "Team",
			ConferencePDFStatus:          "Stato",
			ConferencePDFNote:            "Osservazione dei genitori",
			ConferencePDFByTeam:          "per team",
			ConferencePDFByPerson:        "per persona",
			ConferenceReady:              "non ancora invitato",
			ConferenceBooked:             "iscritto",
			ConferenceAssigned:           "assegnato da Schulkern",
			ConferenceOther:              "desidera un'altra data",
			ConferenceNone:               "nessun colloquio",
			ConferenceOpen:               "ancora aperto",
			ConferenceNotRegistered:      "non iscritto",
			ConferenceNotInvited:         "non invitato",
		},
		En: {
			NoticeConferenceInvited:      "{round} about {student} on {day}: please choose a slot by {until}.",
			NoticeConferenceInvitedFree:  "{round} about {student} on {day}: if you would like a conference, please sign up by {until}. Without a sign-up there is none.",
			NoticeConferenceReminderAll:  "Please sign up by {until} for the conference about {student}.",
			NoticeConferenceReminderFree: "If you would like a conference about {student}, please sign up by {until}. Without a sign-up there is none.",
			NoticeConferenceAssigning:    "Otherwise we assign a slot to you.",
			NoticeConferenceAssigned:     "Conference about {student} on {when} with {teacher}: Schulkern assigned this slot.",
			NoticeConferenceConfirmed:    "Conference about {student} on {when} with {teacher}: the date is settled.",
			NoticeConferenceWithout:      "Conference about {student} on {when}: it takes place without you now.",
			NoticeConferenceAgain:        "Conference about {student} on {when}: the team is not there at that time. Please choose a new slot by {until}.",
			NoticeConferenceDeclined:     "Conference about {student}: another date is not possible. Please choose a free slot by {until}.",
			NoticeConferenceOther:        "Conference about {student}: the family would like another date if possible.",
			NoticeConferenceNone:         "Conference about {student}: the family wants no conference.",
			NoticeConferenceUnplaced:     "{round}: Schulkern found no free time for {n} conferences.",
			NoticeConferenceGone:         "Your conference on {when} does not take place: the child has left the school.",
			NoticeConferenceUnstaffed:    "{round}: {team} has left. {n} conferences need a new team.",
			NoticeConferenceRoundNew:     "{round} on {day}: please check the teams and block the times you are not there.",
			NoticeConferenceRoundOpen:    "{round} on {day}: the slots are open, the parents are invited.",
			NoticeConferenceRoundSettled: "{round} on {day}: the deadline is over, the times are settled.",
			NoticeConferenceNotes:        "Conference about {student} on {when}: the school has shared notes with you.",
			ConferencePDFFile:            "conferences",
			ConferencePDFTime:            "Time",
			ConferencePDFChild:           "Child",
			ConferencePDFParents:         "Guardians",
			ConferencePDFTeam:            "Team",
			ConferencePDFStatus:          "Status",
			ConferencePDFNote:            "Remark of the parents",
			ConferencePDFByTeam:          "by team",
			ConferencePDFByPerson:        "by person",
			ConferenceReady:              "not invited yet",
			ConferenceBooked:             "signed up",
			ConferenceAssigned:           "assigned by Schulkern",
			ConferenceOther:              "would like another date",
			ConferenceNone:               "no conference",
			ConferenceOpen:               "still open",
			ConferenceNotRegistered:      "not signed up",
			ConferenceNotInvited:         "not invited",
		},
	}
}
