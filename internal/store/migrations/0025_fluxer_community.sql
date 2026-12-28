-- The community a Fluxer Instance belongs to, by its ID on the installation;
-- '' on a Voice platform without communities.
ALTER TABLE instances ADD COLUMN community TEXT NOT NULL DEFAULT '';
