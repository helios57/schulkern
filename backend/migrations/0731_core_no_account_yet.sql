-- 0731_core_no_account_yet: whoever has no account yet is one list (REQ-CUST-GOV-009, issue 586); when an invitation left stands with its link in
-- invitations, so the waves go. A change of the coach is told at once (REQ-CUST-GOV-065): the wait of a minute goes, with the notices that were waiting. The
-- families hear of a deputy only when whoever enters her says so (REQ-CUST-GOV-030, issue 519); which of them was told once and sees who stands in stays,
-- as one mark of the appointment.
DROP TABLE invitation_wave_members;
DROP TABLE invitation_waves;

DELETE FROM background_jobs WHERE kind = 'people.coach_notices';
DROP TABLE coach_moves;

ALTER TABLE coach_deputies RENAME COLUMN tell_families TO families_told;
UPDATE coach_deputies d SET families_told = true WHERE NOT families_told AND EXISTS (SELECT 1 FROM coach_deputy_told t WHERE t.deputy_id = d.deputy_id);
DROP TABLE coach_deputy_told;
ALTER TABLE coach_deputies ALTER COLUMN families_told SET DEFAULT false;
