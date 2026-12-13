-- The intended category list. Categories are data, not schema (design.md, "Categories"),
-- so this file is NOT a goose migration: it records the list in git and is run by hand.
--
-- How to change categories:
--   1. Edit this file (add a row, or change a description or type).
--   2. Run the whole file in the Neon SQL Editor as the owner role.
--   3. Commit.
--
-- Safe to run any number of times: a new name is inserted; an existing name gets this file's
-- description and type. It never deletes or renames. Do those by hand (a rename with UPDATE
-- categories SET name = ..., which cascades; a delete is refused while the category is in use),
-- then update this file to match.
--
-- Descriptions are what the enrich LLM reads: spell out the boundaries between categories.
-- The bot's callback_data caps names at 23 bytes.
--
-- Retire this file once the web app's settings page owns categories.

INSERT INTO categories (name, type, description) VALUES
    ('Entertainment', 'expense',  'Cinemas, games, concerts, events and other leisure activities.'),
    ('Food',          'expense',  'Restaurants, cafes, hawker centres, food courts and food delivery. Not supermarkets (Groceries).'),
    ('Groceries',     'expense',  'Supermarkets, grocery stores and wet markets.'),
    ('Health',        'expense',  'Clinics, doctors, dentists, pharmacies, fitness and gyms. Not salons or grooming (Personal Care).'),
    ('Income',        'income',   'Incoming salary and other earned income.'),
    ('Shopping',      'expense',  'General retail and online shopping (e.g. Shopee, Lazada) not covered by another category.'),
    ('Subscriptions', 'expense',  'Recurring streaming services, SaaS and app subscriptions.'),
    ('Transport',     'expense',  'Ride-hailing, public transit, EZ-Link and SimplyGo top-ups, fuel and parking.'),
    ('Utilities',     'expense',  'Electricity, water, gas, telco and internet bills.'),
    ('Credit',        'credit',   'Money back rather than earned: bank interest, rebates, cashback and card credits. Not refunds (those go to the original category).'),
    ('Transfer',      'transfer', 'Money moved between own accounts, loans to or from other people, and credit card bill payments. Never counted as spending.'),
    ('Taxes',         'expense',  'Any kind of tax payment, e.g. IRAS income or property tax.'),
    ('Accommodation', 'expense',  'Hotels, Airbnb, rentals and other lodging bookings. Flights go to Travel.'),
    ('Travel',        'expense',  'Airfare (e.g. SIA, Scoot, Jetstar), flights booked via Trip.com or Expedia, tour packages and travel agencies. Not lodging (Accommodation). Spending during a trip goes to its own category, e.g. a meal abroad is Food.'),
    ('Insurance',     'expense',  'Insurance premiums: life, health, car, home and travel cover.'),
    ('Personal Care', 'expense',  'Grooming services: hair salons, barbers, facials, nails, spas and massages. Not clinics or pharmacies (Health).')
ON CONFLICT (name) DO UPDATE
SET description = EXCLUDED.description,
    type        = EXCLUDED.type;
