package seed

// The modules of the *Modulform Angebot* of the public demo school (wish #184, REQ-TECH-QA-012): courses of interest with a fixed time
// and without weekly hours, on one grid of the *Mittelstufe* that has two *Arten* of its own for them. Their offerings take the *Art*
// over from their module. They stand beside the catalog of the year (entries), so the other offerings and the plans stay as they are.

import (
	"fmt"

	"github.com/helios57/schulkern/backend/internal/core/settings"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/catalog"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/modules"
	"github.com/helios57/schulkern/backend/internal/domain/epochs/offerings"
	epochsv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/epochs/v1"
)

// OffersGrid is the grid of the demo's *Angebote*: the one of the class of Lukas Meier.
const OffersGrid = "Mittelstufe Spielhausen"

// offersSite is the site of OffersGrid, whose windows its offerings take.
var offersSite = GridSites[1]

// DemoOfferType is an *Art* of the *Modulform Angebot* with the school's own label and a colour of the palette.
type DemoOfferType struct {
	Label  string
	Colour int
}

// DemoOfferTypes are the *Arten* OffersGrid has besides DemoTypes.
var DemoOfferTypes = []DemoOfferType{{"draussen", 6}, {"Kochen", 2}}

// DemoOffer is a module of the *Modulform Angebot*: Art is the label of its *Art*, "" the built-in one. Its offering lies on the first
// weekday from Day on with a free teacher, in a window of OffersGrid or, with Start, at that own time.
type DemoOffer struct {
	Title, Subject, Owner, Description, Art string
	Day                                     int
	Start, End                              string
}

// DemoOffers are offered once in every epoch.
var DemoOffers = []DemoOffer{
	{Title: "Tanzen", Subject: "Sport", Owner: "Hofer", Description: "Zu eigener Musik tanzen, ohne Aufgaben und ohne Prüfung.", Day: 2},
	{Title: "Malen", Subject: "Gestalten", Owner: "Ammann", Description: "Frei malen mit Farbe, Kreide und Kohle.", Day: 4},
	{Title: "Kochen", Owner: "Hofer", Description: "Zusammen ein einfaches Zvieri kochen und essen.", Art: "Kochen", Day: 5},
	{Title: "Waldnachmittag", Subject: "Naturlehre", Owner: "Hunziker", Description: "Draussen im Wald spielen, bauen und beobachten.", Art: "draussen", Day: 3, Start: "13:45", End: "15:30"},
}

// offerModules adds DemoOffers to the catalog; the *Arten* they name exist already.
func (y *year) offerModules() error {
	subjects, err := y.ids(`SELECT name, subject_id::text FROM subjects`)
	if err != nil {
		return err
	}
	for _, o := range DemoOffers {
		if y.modules[o.Title], err = modules.Create(y.ctx, y.tx, y.now, y.teachers[o.Owner], modules.Fields{Title: o.Title, SubjectID: subjects[o.Subject],
			Kind: offer, Description: o.Description, TypeLabel: o.Art, TypeBuiltin: o.Art == ""}); err != nil {
			return fmt.Errorf("module %s: %w", o.Title, err)
		}
	}
	return nil
}

// offers creates and releases one offering of each of DemoOffers in an epoch, with a teacher who is free then: its owner when she is.
func (y *year) offers(e catalog.Epoch, grid string, busy agenda) error {
	svc := offerings.NewServiceOn(y.tx, y.at(y.now), y.log)
	ctx := y.as(y.admin)
	for _, o := range DemoOffers {
		f, teacher := y.placeOffer(o, busy)
		if teacher == "" {
			continue
		}
		f.EpochId, f.GridId = e.ID, grid
		if err := y.townOffering(ctx, svc, y.modules[o.Title], teacher, f); err != nil {
			return fmt.Errorf("%s: %w", o.Title, err)
		}
	}
	return nil
}

// placeOffer finds the time of an *Angebot* and a teacher who is free then, and books her; "" when nobody is.
func (y *year) placeOffer(o DemoOffer, busy agenda) (*epochsv1.OfferingFields, string) {
	order := []string{y.teachers[o.Owner]}
	for _, t := range Teachers {
		order = append(order, y.teachers[t.LastName])
	}
	try := func(s slot) string {
		for _, c := range order {
			if busy.free(c, s) {
				busy.book(c, s)
				return c
			}
		}
		return ""
	}
	for n := range settings.Weekdays {
		day := (o.Day-1+n)%settings.Weekdays + 1
		if o.Start != "" {
			if c := try(slot{day, o.Start, o.End}); c != "" {
				return &epochsv1.OfferingFields{Weekday: int32(day), OwnStart: o.Start, OwnEnd: o.End}, c
			}
			continue
		}
		for i, w := range BlockWindows(offersSite, day) {
			if c := try(slot{day, w.Start, w.End}); c != "" {
				return &epochsv1.OfferingFields{Weekday: int32(day), FirstWindow: int32(i + 1), LastWindow: int32(i + 1)}, c
			}
		}
	}
	return nil, ""
}
