-- Alerts fired by the pitch/demo generator. The real scan must never touch
-- them, and "clear demo alerts" must never touch real ones.
ALTER TABLE alerts ADD COLUMN is_demo BOOLEAN NOT NULL DEFAULT false;
