-- The public link of a visit, if it has one (see src/share.ts). In force while share_until is in the future.
ALTER TABLE visits ADD COLUMN share_url TEXT;
ALTER TABLE visits ADD COLUMN share_until INTEGER; -- epoch ms
