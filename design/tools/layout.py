"""Rebuild design/project/canvas.json from the boards on disk.

Usage (repo root):  python design/tools/layout.py
Every screen <Name>.dc.html (desktop, fluid) is placed next to its phone wrapper <Name>Phone.dc.html.
Sections and order are defined below; a screen whose file is missing is skipped. Heights come from each
board's $preview, "is_interactive" from the presence of event handlers. Boards of 794 x 1123 are A4 pages (PDF layouts).
Keeps createdOnFiles and title.
"""
import io, json, os, re

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', 'project')
SECTIONS = [
    ('Design system and adjustable theme', [
        ('Main', 'Design system'), ('ThemeStudio', 'School theme (admin)'), ('Appearance', 'Personal appearance')]),
    ('Sign-in and account', [
        ('Login', 'Login'), ('LoginSent', 'Login: link sent and confirm'), ('Invite', 'Invitation'),
        ('Totp', 'Second factor'), ('Home', 'Start without modules (core)'), ('Account', 'Account and calendar export'), ('Notifications', 'Notifications'), ('Feedback', 'Test build: feedback'),
        ('Demo', 'Public demo: choose a person'), ('ApiAccess', 'API access'), ('ApiDocs', 'API documentation')]),
    ('Students and guardians: find modules and enrol', [
        ('Browse', 'Find modules and enrol'), ('OfferingInfo', 'Module details'), ('Planner', 'Epoch plan (week planner)'),
        ('MyWeek', 'My week and calendar export'), ('SelfModule', 'Propose a self module'), ('Completions', 'Module completions'), ('SelfReflection', 'Self-reflection'),
        ('Reports', 'Epoch and year report'), ('ReportPdf', 'PDF: epoch report (A4)'), ('ReportYearPdf', 'PDF: year report (A4)'),
        ('WeekPlanPdf', 'PDF: week plan (A4)'), ('CataloguePdf', 'PDF: module catalogue (A4)'), ('TimetablePdf', 'PDF: timetable of all offerings (A4)')]),
    ('Communication', [
        ('Announcements', 'Announcements'), ('AnnouncementEdit', 'Write an announcement'), ('AnnouncementDetail', 'Announcement: read, register, receipts'), ('Messages', 'Messages'),
        ('Conferences', 'Conferences'), ('ConferenceRounds', 'Rounds of conferences'), ('ChildCalendar', 'Child calendar'), ('Consents', 'Consents'), ('Volunteers', 'Volunteer shifts'), ('PhoneList', 'Phone numbers of the parents'), ('SchoolPhoneList', 'Phone numbers of the parents (team)'), ('PhoneListPdf', 'PDF: phone numbers of the parents (A4)')]),
    ('Admission', [
        ('Inquiry', 'Public inquiry'), ('Applicant', 'Applicant page'), ('Admissions', 'Admissions'), ('TrialFeedback', 'Trial days and feedback'), ('ContractPdf', 'PDF: school contract (A4)')]),
    ('Teachers and coaches: create, release, decide', [
        ('Modules', 'My modules'), ('ModuleEdit', 'Create a module'), ('OfferingEdit', 'Offer for an epoch and release'),
        ('TeacherWeek', 'Teacher: my week'), ('TeacherModule', 'Participants and completion'), ('ControlSheetPdf', 'PDF: control sheet (A4)'),
        ('CoachPlans', 'Coach: plans of my coachees'), ('PlanOverview', 'Coach and office: the week plans of all coachees'), ('SelfModuleReview', 'Coach: review a self module'),
        ('CoachReports', 'Coach and school: statistics and reports'), ('StatisticsPdf', 'PDF: group overview and school statistics (A4)')]),
    ('Office: people and import', [
        ('Dashboard', 'Dashboard'), ('People', 'People'), ('PersonDetail', 'Person'), ('PersonEdit', 'Add or edit a person'),
        ('RosterImport', 'Roster import (CSV)'), ('Invitations', 'Invitations'), ('Classes', 'Classes and coaches'),
        ('ContactList', 'Telephone list'), ('ContactListPdf', 'PDF: telephone list (A4)'), ('EmergencyList', 'Emergency list'), ('EmergencyListPdf', 'PDF: emergency list (A4)'), ('Diagnoses', 'Diagnoses'), ('DiagnosesPdf', 'PDF: diagnoses (A4)'), ('Diagnosis', 'Diagnoses of a child'), ('ClassList', 'Class list'), ('ClassListPdf', 'PDF: class list (A4)'), ('CoachList', 'Coach list'), ('CoachListPdf', 'PDF: coach list (A4)'), ('ContactRoles', 'Roles of the contact persons')]),
    ('Office: epochs and offerings', [
        ('Epochs', 'Epochs of the year'), ('Catalog', 'Offerings of an epoch'), ('OfferingDetail', 'Offering'),
        ('Enrolments', 'Enrolments and draw'), ('ModuleImport', 'Catalog import (CSV)'),
        ('DaySheet', 'Day sheet (Tagblatt)'), ('DaySheetPdf', 'PDF: day sheet (A4)'), ('WeekOverviewPdf', 'PDF: week overview (A4)'),
        ('SurveyAdmin', 'Surveys: open, remind, questions'), ('SurveyAnswer', 'Survey: answer'), ('SurveyResults', 'Survey: results')]),
    ('Finance: reports, import and income', [
        ('FinanceOverviews', 'Finance overviews'), ('FinanceOverviewPdf', 'PDF: finance overviews (A4)'), ('YearEnd', 'Year-end report'), ('YearEndPdf', 'PDF: year-end report (A4)'),
        ('OpeningImport', 'Import of the open items (CSV)'), ('IncomeDeclaration', 'Income declaration'), ('FinanceSettings', 'Finance settings'), ('ChildcareCertificatePdf', 'PDF: childcare certificate (A4)')]),
    ('Payroll', [
        ('PayrollRuns', 'Payroll runs'), ('PayrollRun', 'One payroll run'), ('StaffPay', 'Pay profiles and import'), ('PayrollSettings', 'Payroll settings'),
        ('PayrollYearEnd', 'Payroll year end'), ('MyPayslips', 'My payslips'), ('PayslipPdf', 'PDF: payslip (A4)'), ('PayrollListPdf', 'PDF: payroll lists (A4)'), ('SalaryCertificatePdf', 'PDF: salary certificate, form 11 (A4)')]),
    ('Half-days, health and reports', [
        ('Schedule', 'Half-days of a child'), ('ScheduleDecision', 'Half-day requests (school admin)'),
        ('HealthProfile', 'Health and emergency contacts'), ('EmergencyCard', 'Emergency card (staff)'), ('HealthAccessLog', 'Health access log (DPO)'),
        ('Documents', 'Documents of a child'), ('LearningReport', 'Learning report'), ('LearningReportPdf', 'PDF: learning report (A4)'),
        ('SupportPlan', 'Support plan'), ('YearReportTemplate', 'Year report: template'), ('YearReport', 'Year report of a child'), ('YearReportTodo', 'Year reports: still open'),
        ('YearReports', 'Year reports by stage, printing'), ('YearReportFamily', 'Year report for the family'), ('YearReportPdf', 'PDF: year report (A4)')]),
    ('Daily life: absences, bus, care, substitutes', [
        ('AbsenceReport', 'Report an absence'), ('Absences', 'Absences of a day'), ('BusTrip', 'Bus trip (tablet)'), ('BusRides', 'Rides of a child'),
        ('CareBooking', 'Book care'), ('CareRoster', 'Care group and check-out (tablet)'), ('PickupList', 'Pickup list'), ('PickupRelease', 'Authorize a pickup'),
        ('Substitutions', 'Substitutions'), ('SettingsDaily', 'Daily settings'), ('BusRoutes', 'Bus lines'), ('BusRiders', 'Bus riders'), ('CareOffers', 'Care groups'), ('BroadcastTemplates', 'Broadcast templates'), ('Printouts', 'Outage printouts'), ('RosterPdf', 'PDF: class list (A4)'),
        ('KitchenListPdf', 'PDF: kitchen list (A4)'), ('BusManifestPdf', 'PDF: bus manifest (A4)'), ('EmergencyCardsPdf', 'PDF: emergency cards (A4)')]),
    ('Safety: roll call, missing child, emergencies', [
        ('AttendanceList', 'Who is here'), ('AttendanceWeekPdf', 'PDF: week overview for the emergency folder (A4)'), ('AssemblyPoint', 'Assembly point'), ('StaffPlan', 'Staff plan'), ('Visits', 'Announced visits'),
        ('RollCall', 'Roll call'), ('MissingCase', 'Missing child'), ('AttendanceOverview', 'Attendance overview'), ('PickupAnnounce', 'Early pickup'),
        ('LeaveRequest', 'Leave request'), ('LeaveQueue', 'Decide leave'), ('TransitionPdf', 'PDF: transition document (A4)'), ('PickupRestrictions', 'Pickup restrictions'),
        ('Broadcast', 'Emergency broadcast'), ('BroadcastStatus', 'Acknowledgements'), ('CallListPdf', 'PDF: call list (A4)'), ('Evacuation', 'Evacuation'),
        ('IncidentReport', 'Accident report'), ('IncidentPdf', 'PDF: accident report (A4)'), ('Excursion', 'Excursion'), ('Medication', 'Medication')]),
    ('Family changes and withdrawal', [
        ('AddressChange', 'Address change'), ('Guardians', 'Info-only view, pickup person, pickup restriction'), ('Withdrawal', 'Withdrawal and exit checklist'),
        ('ProRataInvoicePdf', 'PDF: invoice with calculation (A4)'), ('SchoolConfirmationPdf', 'PDF: school confirmation (A4)')]),
    ('Privacy rights and Microsoft 365', [
        ('Consents', 'Consents'), ('StudentDocuments', 'Documents of a child'), ('DataExport', 'Data export'), ('PrivacyRequest', 'Correct or delete data'),
        ('Privacy', 'Data protection officer'), ('DataExportPdf', 'PDF: data export summary (A4)'), ('PrivacyNotice', 'Privacy notice'), ('ProcessingRegisterPdf', 'PDF: processing register (A4)')]),
    ('School year, release and operations', [
        ('Rollover', 'The next school year'), ('YearStudents', 'Children of the next school year'), ('YearWeeks', 'Half-days and lunch of the next school year'), ('YearFamily', 'The next school year for a family'), ('ReEnrollment', 'Re-enrollment'), ('PupilListPdf', 'PDF: pupil list (A4)'), ('Incident', 'Suspected breach'), ('Maintenance', 'Maintenance and new version')]),
    ('Office: settings and governance', [
        ('SettingsSchool', 'School settings'), ('TimeWindows', 'Time windows'), ('AuditTrail', 'Audit trail'),
        ('Requests', 'Requests'), ('Exports', 'Exports')]),
    ('Logins for external services', [
        ('Logins', 'Logins of the children'), ('LoginEntry', 'Logins: enter for a class'), ('LoginServices', 'Logins: the services of the school'), ('LoginLog', 'Logins: the log'),
        ('LoginSlipPdf', 'PDF: slip of a child (A4)')]),
    ('Week plan of a child', [
        ('WeekTasks', 'Team: week plans of the children'), ('WeekTaskPlan', 'Week plan of a child'), ('WeekTaskForm', 'Coach: make a week plan'), ('WeekTaskLevels', 'Week plans: levels and template')]),
    ('Dates of the school year', [
        ('Dates', 'Dates of the school year'), ('DatesPreview', 'Dates of the next school year, early for the team'), ('DateForm', 'Dates: add or move'), ('DateKinds', 'Dates: the kinds'), ('DateLetters', 'Dates: who has the letter'), ('DateLetter', 'Dates: the letter'), ('DateImport', 'Dates: holidays from a calendar file')]),
    ('The form of the families', [
        ('FormSettings', 'Form of the families: put together'), ('FamilyForms', 'Form: the children of a guardian'), ('FamilyForm', 'Form of a child'), ('FormChanges', 'Office: families that wait'),
        ('FormReview', 'Office: old beside new'), ('FormCheck', 'Office: yearly check and who is open'), ('Permissions', 'What the school asks a family'), ('Allowed', 'Team: what is allowed'), ('PermissionSettings', 'Permissions: what the school asks')]),
    ('Lunch: subscriptions, kitchen, shared devices', [
        ('MealSubscription', 'Lunch subscription'), ('Kitchen', 'Kitchen view (tablet)'), ('LunchList', 'Lunch list'), ('LunchWeekPdf', 'PDF: lunch list of the week (A4)'), ('MenuPlan', 'Weekly menu'), ('StaffMeals', 'Staff and guest meals'),
        ('MealImport', 'Import of the subscriptions (CSV)'), ('Devices', 'Shared devices'), ('DevicePairing', 'Pairing screen on the device')]),
    ('Finance: invoices, payments, dunning', [
        ('BillingRun', 'Billing of a month'), ('Debtor', 'Debtor account'), ('Payments', 'Payments'), ('Dunning', 'Dunning and statements'),
        ('Tariffs', 'Tariffs, contracts, billing details'), ('FinanceExport', 'Accounting export'), ('FamilyFinance', 'Family: invoices'),
        ('QrBillPdf', 'PDF: invoice with QR-bill (A4)'), ('CreditNotePdf', 'PDF: credit note, storno, payout (A4)'), ('StatementPdf', 'PDF: statement and dunning letter (A4)')]),
]
PAIRS_PER_ROW = 4
A4 = (794, 1123)  # fixed PDF pages: no expand, marked as A4 paper
DESK_W, PHONE_W, PHONE_H, GAP, PAIR_GAP, ROW_GAP, TITLE_GAP = 1280, 390, 844, 80, 200, 160, 420


def read(name):
    path = os.path.join(ROOT, name)
    return io.open(path, encoding='utf-8').read() if os.path.exists(path) else None


def preview_size(src):
    m = re.search(r'"\$preview"\s*:\s*\{\s*"width"\s*:\s*(\d+)\s*,\s*"height"\s*:\s*(\d+)', src)
    return (int(m.group(1)), int(m.group(2))) if m else (DESK_W, 900)


index_path = os.path.join(ROOT, 'canvas.json')
old = json.load(io.open(index_path, encoding='utf-8'))
boards, order, notes = {}, [], {}
y = 0
for s, (section, screens) in enumerate(SECTIONS):
    present = [(n, t) for n, t in screens if read(n + '.dc.html')]
    if not present:
        continue
    rows = [present[i:i + PAIRS_PER_ROW] for i in range(0, len(present), PAIRS_PER_ROW)]
    width = 0
    for r, row in enumerate(rows):
        if r == 0:
            title_y = y
            y += 300
        x, row_h = 0, PHONE_H
        for name, title in row:
            src = read(name + '.dc.html')
            w, h = preview_size(src)
            interactive = 'onClick=' in src or 'onChange=' in src
            entry = {'x': x, 'y': y, 'w': w, 'h': h, 'title': title}
            if name != 'Main' and w == DESK_W:
                entry['expand'] = 'fill'
            if (w, h) == A4:
                entry['paper'] = 'a4'
            if interactive:
                entry['is_interactive'] = True
            boards[name + '.dc.html'] = entry
            order.append(name + '.dc.html')
            x += w + GAP
            if read(name + 'Phone.dc.html'):
                p = {'x': x, 'y': y, 'w': PHONE_W, 'h': PHONE_H, 'title': title + ' (phone)'}
                if interactive:
                    p['is_interactive'] = True
                boards[name + 'Phone.dc.html'] = p
                order.append(name + 'Phone.dc.html')
                x += PHONE_W
            x += PAIR_GAP
            row_h = max(row_h, h)
        width = max(width, x - PAIR_GAP)
        y += row_h + ROW_GAP
    notes['t%d' % (s + 1)] = {'x': 0, 'y': title_y, 'text': section, 'kind': 'title1', 'maxW': max(width, 1800)}
    y += TITLE_GAP - ROW_GAP

listed = set(boards)
for f in sorted(os.listdir(ROOT)):
    if f.endswith('.dc.html') and f not in listed:
        print('not in a section (left out of the canvas index):', f)

out = {
    'v': 3, 'createdOnFiles': old['createdOnFiles'], 'title': old.get('title', 'Schulkern Design'),
    'launch': {'view': 'canvas'}, 'pages': [], 'boards': boards, 'order': order, 'notes': notes, 'designSystems': [],
}
io.open(index_path, 'w', encoding='utf-8', newline='\n').write(json.dumps(out, indent=2, ensure_ascii=False) + '\n')
print(len(boards), 'boards in', len(notes), 'sections; canvas height', y)
