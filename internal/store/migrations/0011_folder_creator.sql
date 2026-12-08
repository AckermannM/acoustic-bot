-- The User who created a folder, shown in the Library view. Folders made
-- before this have none, and a deleted User leaves none.
ALTER TABLE folders ADD COLUMN created_by INTEGER REFERENCES users (id) ON DELETE SET NULL;
