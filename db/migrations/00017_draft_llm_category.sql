-- The category the assistant gave a typed payment. A correction that repeats it keeps the category on
-- the old card, which the user may have picked. NULL also for cards made before this column.

-- +goose Up
ALTER TABLE payment_drafts
    ADD COLUMN llm_category text REFERENCES categories (name) ON UPDATE CASCADE ON DELETE SET NULL;

-- +goose Down
ALTER TABLE payment_drafts DROP COLUMN llm_category;
