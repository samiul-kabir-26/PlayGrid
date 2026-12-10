INSERT INTO game_categories (name, slug, sort_order) VALUES
    ('Arcade', 'arcade', 10),
    ('Puzzle', 'puzzle', 20),
    ('Action', 'action', 30),
    ('Sports', 'sports', 40),
    ('Casual', 'casual', 50),
    ('Skill', 'skill', 60)
ON CONFLICT (slug) DO NOTHING;
