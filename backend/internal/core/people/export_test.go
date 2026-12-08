package people

// KeepAnAdmin is keepAnAdmin for the tests: a refusal no command of one active admin can reach
// (she never changes or locks herself), kept as a guard of the invariant.
var KeepAnAdmin = keepAnAdmin

// ListStudents and ClassList are the reads of the class list for the fault test (faults_test.go).
var (
	ListStudents   = listStudents
	ClassList      = classList
	ClassListLimit = classListLimit
)

// LockActorAnd is lockActorAnd for the test of its lock mode (roles_test.go).
var LockActorAnd = lockActorAnd
