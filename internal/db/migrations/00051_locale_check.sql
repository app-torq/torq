-- +goose NO TRANSACTION
-- +goose Up
-- users.locale no longer lists the languages in a CHECK: SQLite can't change
-- a CHECK in place, so every new language would need a rebuild of users. The
-- application validates the language against the ones it ships (i18n.Supported);
-- the database only keeps it from being empty. The table is rebuilt once, as in
-- 00013 (foreign keys off, outside the transaction).
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE users_new (
    id                INTEGER PRIMARY KEY,
    username          TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    display_name      TEXT    NOT NULL,
    role              TEXT    NOT NULL CHECK (role IN ('admin', 'member')),
    locale            TEXT    NOT NULL DEFAULT 'en' CHECK (length(locale) > 0),
    date_format       TEXT    NOT NULL DEFAULT 'YYYY-MM-DD' CHECK (date_format IN ('DD.MM.YYYY', 'YYYY-MM-DD', 'MM/DD/YYYY')),
    number_format     TEXT    NOT NULL DEFAULT 'point' CHECK (number_format IN ('point', 'comma')),
    currency_code     TEXT    NOT NULL DEFAULT 'EUR',
    currency_symbol   TEXT    CHECK (currency_symbol IS NULL OR length(currency_symbol) <= 5),
    disabled_at       TEXT    ,
    created_at        TEXT    NOT NULL,
    updated_at        TEXT    NOT NULL,
    power_unit        TEXT    NOT NULL DEFAULT 'kw' CHECK (power_unit IN ('kw', 'ps', 'hp')),
    time_format       TEXT    NOT NULL DEFAULT '24h' CHECK (time_format IN ('24h', '12h')),
    distance_unit     TEXT    NOT NULL DEFAULT 'km' CHECK (distance_unit IN ('km', 'mi')),
    volume_unit       TEXT    NOT NULL DEFAULT 'l' CHECK (volume_unit IN ('l', 'qt')),
    torque_unit       TEXT    NOT NULL DEFAULT 'nm' CHECK (torque_unit IN ('nm', 'lbft')),
    pressure_unit     TEXT    NOT NULL DEFAULT 'bar' CHECK (pressure_unit IN ('bar', 'psi', 'kpa')),
    displacement_unit TEXT    NOT NULL DEFAULT 'cc' CHECK (displacement_unit IN ('cc', 'l', 'ci'))
, priority_display TEXT NOT NULL DEFAULT 'both' CHECK (priority_display IN ('both', 'color', 'name')), card_tag_limit INTEGER NOT NULL DEFAULT 3 CHECK (card_tag_limit BETWEEN 0 AND 20), role_id INTEGER REFERENCES roles (id), mfa_required INTEGER NOT NULL DEFAULT 0 CHECK (mfa_required IN (0, 1)), email TEXT NOT NULL DEFAULT '' CHECK (length(email) <= 254), email_due_soon INTEGER NOT NULL DEFAULT 0 CHECK (email_due_soon IN (0, 1)), email_overdue INTEGER NOT NULL DEFAULT 0 CHECK (email_overdue IN (0, 1)), email_weekly INTEGER NOT NULL DEFAULT 0 CHECK (email_weekly IN (0, 1)), email_monthly INTEGER NOT NULL DEFAULT 0 CHECK (email_monthly IN (0, 1)), email_weekly_sent_on TEXT, email_monthly_sent_on TEXT, email_confirmed_at TEXT, invited_at TEXT, invited_by INTEGER REFERENCES users (id) ON DELETE SET NULL, length_unit TEXT NOT NULL DEFAULT 'mm' CHECK (length_unit IN ('mm', 'in')), fuel_economy_unit TEXT NOT NULL DEFAULT 'l_per_100km'
    CHECK (fuel_economy_unit IN ('l_per_100km', 'km_per_l', 'mpg_us', 'mpg_uk')));

INSERT INTO users_new (id, username, display_name, role, locale, date_format, number_format, currency_code, currency_symbol, disabled_at, created_at, updated_at, power_unit, time_format, distance_unit, volume_unit, torque_unit, pressure_unit, displacement_unit, priority_display, card_tag_limit, role_id, mfa_required, email, email_due_soon, email_overdue, email_weekly, email_monthly, email_weekly_sent_on, email_monthly_sent_on, email_confirmed_at, invited_at, invited_by, length_unit, fuel_economy_unit)
SELECT id, username, display_name, role, locale, date_format, number_format, currency_code, currency_symbol, disabled_at, created_at, updated_at, power_unit, time_format, distance_unit, volume_unit, torque_unit, pressure_unit, displacement_unit, priority_display, card_tag_limit, role_id, mfa_required, email, email_due_soon, email_overdue, email_weekly, email_monthly, email_weekly_sent_on, email_monthly_sent_on, email_confirmed_at, invited_at, invited_by, length_unit, fuel_economy_unit
FROM users;

DROP TABLE users;

ALTER TABLE users_new RENAME TO users;

CREATE INDEX users_role ON users (role_id);
CREATE UNIQUE INDEX users_email ON users (lower(email)) WHERE email <> '';

PRAGMA foreign_key_check;

COMMIT;

PRAGMA foreign_keys = ON;
