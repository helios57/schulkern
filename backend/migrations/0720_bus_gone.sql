-- 0720_bus_gone: the school has no page of its own bus any more (issue 586): its lines, stops, timetables and who rode them go. The notices about it go
-- as well, because nothing renders them.
DROP FUNCTION bus_rides(date, date);
DROP FUNCTION bus_afternoon(text, smallint, time);
DROP TABLE bus_riders, bus_subscriptions, bus_timetable_stops, bus_timetables, bus_stops, bus_routes;
DELETE FROM notifications WHERE kind LIKE 'bus.%';
