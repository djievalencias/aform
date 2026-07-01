-- aform database schema

CREATE TABLE IF NOT EXISTS admins (
    id SERIAL PRIMARY KEY,
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    created_at TIMESTAMP DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS forms (
    id SERIAL PRIMARY KEY,
    admin_id INT REFERENCES admins(id),
    title VARCHAR(255) NOT NULL,
    description TEXT DEFAULT '',
    slug VARCHAR(100) UNIQUE NOT NULL,
    is_published BOOLEAN DEFAULT FALSE,
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS questions (
    id SERIAL PRIMARY KEY,
    form_id INT REFERENCES forms(id) ON DELETE CASCADE,
    type VARCHAR(20) NOT NULL,
    label VARCHAR(500) NOT NULL,
    options JSONB,
    position INT NOT NULL,
    is_required BOOLEAN DEFAULT FALSE
);

CREATE TABLE IF NOT EXISTS submissions (
    id SERIAL PRIMARY KEY,
    form_id INT REFERENCES forms(id) ON DELETE CASCADE,
    submitted_at TIMESTAMP DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS answers (
    id SERIAL PRIMARY KEY,
    submission_id INT REFERENCES submissions(id) ON DELETE CASCADE,
    question_id INT REFERENCES questions(id) ON DELETE CASCADE,
    value TEXT
);

-- Indexes for common queries
CREATE INDEX IF NOT EXISTS idx_forms_admin_id ON forms(admin_id);
CREATE INDEX IF NOT EXISTS idx_forms_slug ON forms(slug);
CREATE INDEX IF NOT EXISTS idx_questions_form_id ON questions(form_id);
CREATE INDEX IF NOT EXISTS idx_submissions_form_id ON submissions(form_id);
CREATE INDEX IF NOT EXISTS idx_answers_submission_id ON answers(submission_id);
