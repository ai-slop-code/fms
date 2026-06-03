-- SQLite cannot DROP COLUMN before 3.35; modernc.org/sqlite supports it, but to
-- stay portable the down migration recreates transactions without the loan
-- columns is avoided. The loan tables and index are dropped; the additive
-- transaction columns are left in place (harmless, nullable).

DROP INDEX IF EXISTS idx_refix_product;
DROP TABLE IF EXISTS loan_refix_periods;
DROP TABLE IF EXISTS loan_terms;
