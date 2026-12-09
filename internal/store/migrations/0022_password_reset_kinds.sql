-- How a password-reset link came about: issued by a User manager, sent by
-- email from the sign-in form, or sent in chat by !reset. The Feature
-- switch for password reset by email refuses only emailed links. Links
-- from before this column count as issued, so the switch never refuses
-- them.
ALTER TABLE password_resets ADD COLUMN kind TEXT NOT NULL DEFAULT 'issued'
    CHECK (kind IN ('issued', 'email', 'chat'));
