-- 012: User-defined family groups containing multiple families.
CREATE TABLE IF NOT EXISTS family_groups (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_family_groups_user_id ON family_groups(user_id);

CREATE TABLE IF NOT EXISTS family_group_members (
    group_id UUID NOT NULL REFERENCES family_groups(id) ON DELETE CASCADE,
    family_id UUID NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_id, family_id)
);

CREATE INDEX IF NOT EXISTS idx_family_group_members_family_id ON family_group_members(family_id);
