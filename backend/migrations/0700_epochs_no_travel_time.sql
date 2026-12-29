-- 0700_epochs_no_travel_time: nobody travels between the sites (issue 586), so two offerings overlap by their times alone.
DROP FUNCTION site_travel_minutes(uuid, uuid);
DROP TABLE site_travel;
