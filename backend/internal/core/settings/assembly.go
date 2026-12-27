package settings

// What a start of the server runs of this package, in one file: the program keeps its functions in the order of the files and comes into memory in
// pieces of 64 KB, so together they cost one piece and spread over the package one each (REQ-TECH-SYS-001).

// FactName implements feature.Fact.
func (CoDecideGradeChanged) FactName() string { return "CoDecideGradeChanged" }

// AddCalendar registers a feature's CalendarEffects (feature.Registrar, while the installation starts).
func (u *Usages) AddCalendar(x CalendarEffects) { u.calendar = append(u.calendar, x) }

// AddEffects registers a feature's WindowEffects (feature.Registrar, while the installation starts).
func (u *Usages) AddEffects(x WindowEffects) { u.effects = append(u.effects, x) }

// Add registers a feature's Usage (feature.Registrar, while the installation starts).
func (u *Usages) Add(x Usage) { u.list = append(u.list, x) }
