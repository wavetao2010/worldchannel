use std::path::PathBuf;

use directories::ProjectDirs;
use reqwest::Url;

use crate::error::AppError;

const API_BASE_URL_ERROR: &str = "WORLDCHANNEL_API_BASE_URL must use https, or explicit loopback http with WORLDCHANNEL_ALLOW_INSECURE_TRANSPORT=1";

#[derive(Clone, Debug)]
pub struct AppConfig {
    pub api_base_url: String,
    pub device_id: String,
    pub data_dir: PathBuf,
    pub db_path: PathBuf,
}

impl AppConfig {
    pub fn load() -> Result<Self, AppError> {
        let project_dirs = ProjectDirs::from("com", "worldchannel", "WorldChannelDesktop")
            .ok_or(AppError::Config("failed to resolve project directories"))?;
        let data_dir = project_dirs.data_local_dir().to_path_buf();
        std::fs::create_dir_all(&data_dir)?;

        let api_base_url = std::env::var("WORLDCHANNEL_API_BASE_URL")
            .ok()
            .filter(|value| !value.trim().is_empty())
            .unwrap_or_else(|| "https://localhost:8443".to_string());
        let device_id = std::env::var("WORLDCHANNEL_DEVICE_ID")
            .ok()
            .filter(|value| !value.trim().is_empty())
            .unwrap_or_else(|| format!("desktop-{}", uuid::Uuid::new_v4()));
        let db_path = data_dir.join("worldchannel.db");

        validate_api_base_url(&api_base_url)?;

        Ok(Self {
            api_base_url,
            device_id,
            data_dir,
            db_path,
        })
    }
}

pub(crate) fn validate_api_base_url(raw: &str) -> Result<(), AppError> {
    validate_transport_url(
        raw,
        "https",
        "http",
        allow_insecure_transport(),
        API_BASE_URL_ERROR,
    )
}

fn validate_transport_url(
    raw: &str,
    secure_scheme: &str,
    insecure_scheme: &str,
    allow_insecure_loopback: bool,
    error_message: &'static str,
) -> Result<(), AppError> {
    let url = Url::parse(raw).map_err(|_| AppError::Config(error_message))?;

    match url.scheme() {
        scheme if scheme == secure_scheme => Ok(()),
        scheme if scheme == insecure_scheme && allow_insecure_loopback && is_loopback_host(&url) => {
            Ok(())
        }
        _ => Err(AppError::Config(error_message)),
    }
}

fn allow_insecure_transport() -> bool {
    matches!(
        std::env::var("WORLDCHANNEL_ALLOW_INSECURE_TRANSPORT").as_deref(),
        Ok("1") | Ok("true") | Ok("TRUE") | Ok("yes") | Ok("YES")
    )
}

fn is_loopback_host(url: &Url) -> bool {
    matches!(url.host_str(), Some("localhost" | "127.0.0.1" | "::1"))
}

#[cfg(test)]
mod tests {
    use super::validate_transport_url;

    #[test]
    fn accepts_secure_api_url() {
        assert!(validate_transport_url(
            "https://chat.example.com",
            "https",
            "http",
            false,
            "invalid"
        )
        .is_ok());
    }

    #[test]
    fn rejects_insecure_url_without_opt_in() {
        assert!(validate_transport_url(
            "http://localhost:8080",
            "https",
            "http",
            false,
            "invalid"
        )
        .is_err());
    }

    #[test]
    fn accepts_insecure_loopback_with_opt_in() {
        assert!(validate_transport_url(
            "http://127.0.0.1:8080",
            "https",
            "http",
            true,
            "invalid"
        )
        .is_ok());
    }

    #[test]
    fn rejects_insecure_non_loopback_even_with_opt_in() {
        assert!(validate_transport_url(
            "http://example.com",
            "https",
            "http",
            true,
            "invalid"
        )
        .is_err());
    }
}
