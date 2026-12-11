-- Old addresses are looked up without regard to case: rules are written as
-- the old site had them (/Commercial_Waste.php), and links in any case reach
-- them.

-- +goose Up
create index redirects_from_path_lower on redirects (lower(from_path));

-- +goose Down
drop index redirects_from_path_lower;
