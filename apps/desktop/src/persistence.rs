use std::path::Path;

use rusqlite::{params, Connection};

use crate::config::AppConfig;
use crate::error::AppError;
use crate::state::SettingRow;

pub struct Persistence {
    connection: Connection,
}

impl Persistence {
    pub fn open(path: &Path) -> Result<Self, AppError> {
        let connection = Connection::open(path)?;
        let persistence = Self { connection };
        persistence.migrate()?;
        Ok(persistence)
    }

    fn migrate(&self) -> Result<(), AppError> {
        self.connection.execute_batch(
            "
            CREATE TABLE IF NOT EXISTS app_meta (
                key TEXT PRIMARY KEY,
                value TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS conversation_cache (
                id TEXT PRIMARY KEY,
                title TEXT NOT NULL,
                preview TEXT NOT NULL,
                unread_count INTEGER NOT NULL DEFAULT 0,
                updated_at TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS message_cache (
                id TEXT PRIMARY KEY,
                conversation_id TEXT NOT NULL,
                sender_name TEXT NOT NULL,
                body TEXT NOT NULL,
                direction TEXT NOT NULL,
                delivery TEXT NOT NULL,
                sent_at TEXT NOT NULL
            );

            CREATE TABLE IF NOT EXISTS drafts (
                conversation_id TEXT PRIMARY KEY,
                body TEXT NOT NULL
            );
            ",
        )?;
        Ok(())
    }

    pub fn seed_scaffold_data(&self, config: &AppConfig) -> Result<(), AppError> {
        let items = [
            ("api_base_url", config.api_base_url.as_str()),
            ("device_id", config.device_id.as_str()),
        ];

        for (key, value) in items {
            self.connection.execute(
                "INSERT INTO app_meta(key, value) VALUES(?1, ?2)
                 ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                params![key, value],
            )?;
        }

        Ok(())
    }

    pub fn settings_rows(&self, config: &AppConfig) -> Result<Vec<SettingRow>, AppError> {
        let mut statement = self.connection.prepare(
            "SELECT key, value FROM app_meta ORDER BY key ASC",
        )?;
        let rows = statement.query_map([], |row| {
            Ok(SettingRow {
                title: row.get::<_, String>(0)?,
                value: row.get::<_, String>(1)?,
            })
        })?;

        let mut settings = Vec::new();
        for row in rows {
            settings.push(row?);
        }
        settings.push(SettingRow {
            title: "db_path".to_string(),
            value: config.db_path.display().to_string(),
        });
        settings.push(SettingRow {
            title: "data_dir".to_string(),
            value: config.data_dir.display().to_string(),
        });
        Ok(settings)
    }
}
