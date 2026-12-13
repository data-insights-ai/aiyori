-- contract: v0.1.14 the density check is replaced by a wider one that admits spacious; every row an earlier release wrote passes it, and after a rollback that release shows a spacious density as comfortable, with no density selected in its settings
-- Density has a third step, spacious, as the design system's
-- (@data-insights-ai/ui 0.47.0): controls, rows and gaps about a seventh
-- larger than comfortable. The table lock that replacing the check takes
-- waits at most a few seconds behind a running query; on a timeout the
-- migration changes nothing and fails, and running it again retries it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.preferences DROP CONSTRAINT preferences_density_check,
    ADD CONSTRAINT preferences_density_check CHECK (density IN ('comfortable', 'compact', 'spacious'));
