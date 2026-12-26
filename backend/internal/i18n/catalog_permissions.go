package i18n

// The permissions of a child (REQ-CUST-GOV-083, -084): the notices ({student} is the child, {topic} what is asked, {answer} the answer, {name} who answered) and
// the printed list. {audience} is the name of a photo audience.
const (
	NoticeTopicPermissions     Key = "notice.topic.permissions"
	NoticePermissionAsked      Key = "notice.permissions.asked"
	NoticePermissionWithdrawal Key = "notice.permissions.withdrawal"
	NoticePermissionOther      Key = "notice.permissions.other"
	NoticePermissionTeam       Key = "notice.permissions.team"
	NoticePermissionPhotosOut  Key = "notice.permissions.photos_out"
	NoticePermissionHolds      Key = "notice.permissions.holds"
	NoticePermissionOwn        Key = "notice.permissions.own"
	NoticePermissionAgain      Key = "notice.permissions.again"
	NoticePermissionChild      Key = "notice.permissions.child"
	NoticePermissionMissing    Key = "notice.permissions.missing"
	PermissionPhotos           Key = "permissions.photos"
	PermissionOpen             Key = "permissions.open"
	AllowedTitle               Key = "allowed.title"
	AllowedFile                Key = "allowed.file"
	AllowedFoot                Key = "allowed.foot"
	AllowedChild               Key = "allowed.child"
	AllowedWhat                Key = "allowed.what"
	AllowedClass               Key = "allowed.class"
	AllowedFrom                Key = "allowed.from"
	AllowedYes                 Key = "allowed.yes"
	AllowedNo                  Key = "allowed.no"
	AllowedWithdrawal          Key = "allowed.withdrawal"
)

// Swiss German writes ss, never the sharp s (AGENTS.md §5).
func permissionCatalogs() map[Locale]map[Key]string {
	return map[Locale]map[Key]string{
		DeCH: {
			NoticeTopicPermissions:     "Einwilligungen",
			NoticePermissionAsked:      "Für {student} wartet eine Antwort zu «{topic}». Sie gilt, sobald du sie übernimmst.",
			NoticePermissionWithdrawal: "Für {student} ist ein Widerruf zu «{topic}» gemeldet. Bis du ihn übernimmst, gilt die bisherige Antwort.",
			NoticePermissionOther:      "{name} hat für {student} zu «{topic}» geantwortet: {answer}.",
			NoticePermissionTeam:       "Für {student} gilt bei «{topic}» jetzt: {answer}.",
			NoticePermissionPhotosOut:  "Bitte nehmt schon veröffentlichte Fotos und Videos mit dem Kind weg.",
			NoticePermissionHolds:      "Die Antwort für {student} zu «{topic}» gilt jetzt: {answer}.",
			NoticePermissionOwn:        "Deine Antwort zu «{topic}» gilt jetzt: {answer}.",
			NoticePermissionAgain:      "Die Schule fragt zu «{topic}» etwas Neues. Bitte antworte für {student} noch einmal.",
			NoticePermissionChild:      "Die Schule fragt zu «{topic}» neu auch {student} selbst. Es ist erst wieder erlaubt, wenn auch diese Antwort da ist.",
			NoticePermissionMissing:    "Die Schule fragt dich zu «{topic}». Deine Antwort fehlt noch.",
			PermissionPhotos:           "Fotos und Videos: {audience}",
			PermissionOpen:             "noch nicht beantwortet",
			AllowedTitle:               "Was ist erlaubt",
			AllowedFile:                "was-ist-erlaubt",
			AllowedFoot:                "Vertraulich, nur für das Team. «Noch nicht beantwortet» heisst: nicht erlaubt, bis eine Antwort da ist.",
			AllowedChild:               "Kind",
			AllowedWhat:                "Was gilt",
			AllowedClass:               "Klasse",
			AllowedFrom:                "Eintritt am {date}",
			AllowedYes:                 "erlaubt",
			AllowedNo:                  "nicht erlaubt",
			AllowedWithdrawal:          "Widerruf gemeldet",
		},
		FrCH: {
			NoticeTopicPermissions:     "Autorisations",
			NoticePermissionAsked:      "Une réponse pour {student} à «{topic}» attend. Elle est valable dès que tu la reprends.",
			NoticePermissionWithdrawal: "Un retrait est annoncé pour {student} à «{topic}». La réponse précédente reste valable jusqu'à ce que tu le reprennes.",
			NoticePermissionOther:      "{name} a répondu pour {student} à «{topic}»: {answer}.",
			NoticePermissionTeam:       "Pour {student}, voici ce qui est valable pour «{topic}»: {answer}.",
			NoticePermissionPhotosOut:  "Merci de retirer les photos et vidéos déjà publiées avec cet enfant.",
			NoticePermissionHolds:      "La réponse pour {student} à «{topic}» est maintenant valable: {answer}.",
			NoticePermissionOwn:        "Ta réponse à «{topic}» est maintenant valable: {answer}.",
			NoticePermissionAgain:      "L'école pose une nouvelle question pour «{topic}». Merci de répondre encore une fois pour {student}.",
			NoticePermissionChild:      "L'école demande désormais aussi l'avis de {student} pour «{topic}». Ce n'est de nouveau autorisé qu'avec cette réponse.",
			NoticePermissionMissing:    "L'école te pose une question sur «{topic}». Ta réponse manque encore.",
			PermissionPhotos:           "Photos et vidéos: {audience}",
			PermissionOpen:             "pas encore de réponse",
			AllowedTitle:               "Ce qui est autorisé",
			AllowedFile:                "ce-qui-est-autorise",
			AllowedFoot:                "Confidentiel, réservé à l'équipe. «Pas encore de réponse» signifie: pas autorisé jusqu'à ce qu'une réponse arrive.",
			AllowedChild:               "Enfant",
			AllowedWhat:                "Ce qui est valable",
			AllowedClass:               "Classe",
			AllowedFrom:                "arrive le {date}",
			AllowedYes:                 "autorisé",
			AllowedNo:                  "pas autorisé",
			AllowedWithdrawal:          "retrait annoncé",
		},
		ItCH: {
			NoticeTopicPermissions:     "Autorizzazioni",
			NoticePermissionAsked:      "Per {student} attende una risposta a «{topic}». Vale appena la riprendi.",
			NoticePermissionWithdrawal: "Per {student} è stata annunciata una revoca per «{topic}». Finché non la riprendi vale la risposta precedente.",
			NoticePermissionOther:      "{name} ha risposto per {student} a «{topic}»: {answer}.",
			NoticePermissionTeam:       "Per {student} ora vale per «{topic}»: {answer}.",
			NoticePermissionPhotosOut:  "Per favore togliete le foto e i video già pubblicati con questo bambino.",
			NoticePermissionHolds:      "La risposta per {student} a «{topic}» ora vale: {answer}.",
			NoticePermissionOwn:        "La tua risposta a «{topic}» ora vale: {answer}.",
			NoticePermissionAgain:      "La scuola pone una nuova domanda per «{topic}». Per favore rispondi ancora una volta per {student}.",
			NoticePermissionChild:      "Per «{topic}» la scuola ora chiede anche a {student}. È di nuovo permesso solo quando arriva anche questa risposta.",
			NoticePermissionMissing:    "La scuola ti chiede qualcosa su «{topic}». Manca ancora la tua risposta.",
			PermissionPhotos:           "Foto e video: {audience}",
			PermissionOpen:             "non ancora risposto",
			AllowedTitle:               "Che cosa è permesso",
			AllowedFile:                "che-cosa-e-permesso",
			AllowedFoot:                "Riservato, solo per il team. «Non ancora risposto» significa: non permesso finché non c'è una risposta.",
			AllowedChild:               "Bambino",
			AllowedWhat:                "Che cosa vale",
			AllowedClass:               "Classe",
			AllowedFrom:                "arriva il {date}",
			AllowedYes:                 "permesso",
			AllowedNo:                  "non permesso",
			AllowedWithdrawal:          "revoca annunciata",
		},
		En: {
			NoticeTopicPermissions:     "Permissions",
			NoticePermissionAsked:      "An answer about “{topic}” is waiting for {student}. It holds once you take it over.",
			NoticePermissionWithdrawal: "A withdrawal of “{topic}” was reported for {student}. Until you take it over, the previous answer holds.",
			NoticePermissionOther:      "{name} answered “{topic}” for {student}: {answer}.",
			NoticePermissionTeam:       "For {student}, this now holds for “{topic}”: {answer}.",
			NoticePermissionPhotosOut:  "Please take down photos and videos of the child that are already published.",
			NoticePermissionHolds:      "The answer about “{topic}” for {student} now holds: {answer}.",
			NoticePermissionOwn:        "Your answer about “{topic}” now holds: {answer}.",
			NoticePermissionAgain:      "The school asks something new about “{topic}”. Please answer again for {student}.",
			NoticePermissionChild:      "The school now asks {student} about “{topic}” too. It is allowed again only once this answer is there as well.",
			NoticePermissionMissing:    "The school asks you about “{topic}”. Your answer is still missing.",
			PermissionPhotos:           "Photos and videos: {audience}",
			PermissionOpen:             "not answered yet",
			AllowedTitle:               "What is allowed",
			AllowedFile:                "what-is-allowed",
			AllowedFoot:                "Confidential, for the team only. “Not answered yet” means: not allowed until there is an answer.",
			AllowedChild:               "Child",
			AllowedWhat:                "What holds",
			AllowedClass:               "Class",
			AllowedFrom:                "starts on {date}",
			AllowedYes:                 "allowed",
			AllowedNo:                  "not allowed",
			AllowedWithdrawal:          "withdrawal reported",
		},
	}
}
