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
        ('Main', 'Design system'),
    ]),
    ('Communication', [
        ('Volunteers', 'Volunteer shifts'),
    ]),
    ('Admission', [
        ('Inquiry', 'Public inquiry'),
        ('Applicant', 'Applicant page'),
        ('Admissions', 'Admissions'),
        ('TrialFeedback', 'Trial days and feedback'),
        ('ContractPdf', 'PDF: school contract (A4)'),
    ]),
    ('Finance: reports, import and income', [
        ('FinanceOverviews', 'Finance overviews'),
        ('FinanceOverviewPdf', 'PDF: finance overviews (A4)'),
        ('YearEnd', 'Year-end report'),
        ('YearEndPdf', 'PDF: year-end report (A4)'),
        ('OpeningImport', 'Import of the open items (CSV)'),
        ('IncomeDeclaration', 'Income declaration'),
        ('FinanceSettings', 'Finance settings'),
        ('ChildcareCertificatePdf', 'PDF: childcare certificate (A4)'),
    ]),
    ('Half-days, health and reports', [
        ('LearningReport', 'Learning report'),
        ('LearningReportPdf', 'PDF: learning report (A4)'),
        ('SupportPlan', 'Support plan'),
    ]),
    ('Daily life: absences, care, substitutes', [
        ('CareRoster', 'Care group and check-out (tablet)'),
        ('PickupList', 'Pickup list'),
        ('PickupRelease', 'Authorize a pickup'),
        ('Substitutions', 'Substitutions'),
        ('Printouts', 'Outage printouts'),
        ('RosterPdf', 'PDF: class list (A4)'),
        ('KitchenListPdf', 'PDF: kitchen list (A4)'),
        ('EmergencyCardsPdf', 'PDF: emergency cards (A4)'),
    ]),
    ('Safety: roll call, missing child, emergencies', [
        ('PickupAnnounce', 'Early pickup'),
        ('LeaveRequest', 'Leave request'),
        ('LeaveQueue', 'Decide leave'),
        ('TransitionPdf', 'PDF: transition document (A4)'),
        ('Broadcast', 'Emergency broadcast'),
        ('BroadcastStatus', 'Acknowledgements'),
        ('CallListPdf', 'PDF: call list (A4)'),
        ('Evacuation', 'Evacuation'),
        ('IncidentReport', 'Accident report'),
        ('IncidentPdf', 'PDF: accident report (A4)'),
        ('Excursion', 'Excursion'),
        ('Medication', 'Medication'),
    ]),
    ('Family changes and withdrawal', [
        ('AddressChange', 'Address change'),
        ('Withdrawal', 'Withdrawal and exit checklist'),
        ('ProRataInvoicePdf', 'PDF: invoice with calculation (A4)'),
        ('SchoolConfirmationPdf', 'PDF: school confirmation (A4)'),
    ]),
    ('Privacy rights and Microsoft 365', [
        ('StudentDocuments', 'Documents of a child'),
        ('DataExport', 'Data export'),
        ('PrivacyRequest', 'Correct or delete data'),
        ('Privacy', 'Data protection officer'),
        ('DataExportPdf', 'PDF: data export summary (A4)'),
        ('PrivacyNotice', 'Privacy notice'),
        ('ProcessingRegisterPdf', 'PDF: processing register (A4)'),
    ]),
    ('School year, release and operations', [
        ('YearWeeks', 'Half-days and lunch of the next school year'),
        ('YearFamily', 'The next school year for a family'),
        ('ReEnrollment', 'Re-enrollment'),
        ('PupilListPdf', 'PDF: pupil list (A4)'),
        ('Incident', 'Suspected breach'),
        ('Maintenance', 'Maintenance and new version'),
    ]),
    ('Finance: invoices, payments, dunning', [
        ('BillingRun', 'Billing of a month'),
        ('Debtor', 'Debtor account'),
        ('Payments', 'Payments'),
        ('Dunning', 'Dunning and statements'),
        ('Tariffs', 'Tariffs, contracts, billing details'),
        ('FinanceExport', 'Accounting export'),
        ('FamilyFinance', 'Family: invoices'),
        ('QrBillPdf', 'PDF: invoice with QR-bill (A4)'),
        ('CreditNotePdf', 'PDF: credit note, storno, payout (A4)'),
        ('StatementPdf', 'PDF: statement and dunning letter (A4)'),
    ]),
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
