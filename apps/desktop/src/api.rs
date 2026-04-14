use std::time::Duration;

use chrono::{DateTime, Local, Utc};
use reqwest::{Method, StatusCode, Url};
use serde::{de::DeserializeOwned, Deserialize, Serialize};

use crate::config::validate_api_base_url;
use crate::error::AppError;
use crate::state::{Contact, ConversationSummary, Group, Message, MessageDelivery, MessageDirection, Session, SettingRow};

#[derive(Clone)]
pub struct ApiClient {
    base_url: Url,
    client: reqwest::blocking::Client,
}

impl ApiClient {
    pub fn new(base_url: &str) -> Result<Self, AppError> {
        validate_api_base_url(base_url)?;
        let base_url = Url::parse(base_url).map_err(|_| AppError::Config("invalid API base URL"))?;
        let client = reqwest::blocking::Client::builder()
            .connect_timeout(Duration::from_secs(5))
            .timeout(Duration::from_secs(15))
            .build()?;
        Ok(Self { base_url, client })
    }

    pub fn login_and_bootstrap(
        &self,
        login: &str,
        password: &str,
        device_name: &str,
    ) -> Result<LoginBootstrap, AppError> {
        let login = login.trim();
        let password = password;
        let device_name = device_name.trim();
        if login.is_empty() {
            return Err(AppError::Validation("login is required"));
        }
        if password.is_empty() {
            return Err(AppError::Validation("password is required"));
        }
        if device_name.is_empty() {
            return Err(AppError::Validation("device name is required"));
        }

        let auth = self.post::<LoginRequest, AuthSession>(
            "/v1/auth/login",
            None,
            &LoginRequest {
                login: login.to_string(),
                password: password.to_string(),
                device_name: device_name.to_string(),
            },
        )?;

        let bearer = format!("Bearer {}", auth.tokens.access_token);
        let me = self.get::<UserProfile>("/v1/users/me", Some(&bearer))?;
        let conversations = self.get::<ListConversationsResponse>("/v1/conversations", Some(&bearer))?;
        let contacts = self.get::<ListContactsResponse>("/v1/contacts", Some(&bearer))?;
        let groups = self.get::<ListGroupsResponse>("/v1/groups", Some(&bearer))?;
        let user_settings = self.get::<UserSettings>("/v1/settings", Some(&bearer))?;

        Ok(LoginBootstrap {
            session: Session {
                user_id: me.user_id.clone(),
                login: login.to_string(),
                display_name: me.display_name.clone(),
                access_token: auth.tokens.access_token,
            },
            conversations: conversations
                .items
                .into_iter()
                .map(ConversationSummary::from)
                .collect(),
            contacts: contacts.items.into_iter().map(Contact::from).collect(),
            groups: groups.items.into_iter().map(Group::from).collect(),
            settings: settings_rows(&self.base_url, device_name, user_settings),
            status_text: format!(
                "Signed in as {}. Server data loaded successfully.",
                me.display_name
            ),
        })
    }

    pub fn fetch_messages(
        &self,
        bearer_token: &str,
        conversation_id: &str,
        current_user_id: &str,
        current_display_name: &str,
        peer_name: Option<&str>,
    ) -> Result<Vec<Message>, AppError> {
        let conversation_id = conversation_id.trim();
        if conversation_id.is_empty() {
            return Err(AppError::Validation("conversation id is required"));
        }

        let response = self.get::<ListMessagesResponse>(
            &format!("/v1/conversations/{conversation_id}/messages"),
            Some(bearer_token),
        )?;

        let mut items: Vec<Message> = response
            .items
            .into_iter()
            .map(|item| Message::from_api(item, current_user_id, current_display_name, peer_name))
            .collect();
        items.reverse();
        Ok(items)
    }

    pub fn send_text_message(
        &self,
        bearer_token: &str,
        conversation_id: &str,
        text: &str,
        current_user_id: &str,
        current_display_name: &str,
    ) -> Result<Message, AppError> {
        let conversation_id = conversation_id.trim();
        let text = text.trim();
        if conversation_id.is_empty() {
            return Err(AppError::Validation("conversation id is required"));
        }
        if text.is_empty() {
            return Err(AppError::Validation("message cannot be empty"));
        }

        let message = self.post::<SendTextMessageRequest, ApiMessage>(
            &format!("/v1/conversations/{conversation_id}/messages"),
            Some(bearer_token),
            &SendTextMessageRequest {
                client_msg_id: format!("cli_{}", Utc::now().timestamp_millis()),
                text: text.to_string(),
            },
        )?;

        Ok(Message::from_api(
            message,
            current_user_id,
            current_display_name,
            None,
        ))
    }

    pub fn logout(&self, bearer_token: &str) -> Result<(), AppError> {
        self.request::<(), EmptyResponse>(Method::POST, "/v1/auth/logout", Some(bearer_token), None)
            .map(|_| ())
    }

    fn get<T>(&self, path: &str, bearer_token: Option<&str>) -> Result<T, AppError>
    where
        T: DeserializeOwned,
    {
        self.request(Method::GET, path, bearer_token, Option::<&()>::None)
    }

    fn post<B, T>(&self, path: &str, bearer_token: Option<&str>, body: &B) -> Result<T, AppError>
    where
        B: Serialize + ?Sized,
        T: DeserializeOwned,
    {
        self.request(Method::POST, path, bearer_token, Some(body))
    }

    fn build_url(&self, path: &str) -> Result<Url, AppError> {
        let mut url = self.base_url.clone();
        let mut segments = url
            .path_segments_mut()
            .map_err(|_| AppError::Config("invalid API base URL"))?;

        for segment in path.trim_start_matches('/').split('/') {
            if !segment.is_empty() {
                segments.push(segment);
            }
        }
        drop(segments);
        Ok(url)
    }

    fn request<B, T>(
        &self,
        method: Method,
        path: &str,
        bearer_token: Option<&str>,
        body: Option<&B>,
    ) -> Result<T, AppError>
    where
        B: Serialize + ?Sized,
        T: DeserializeOwned,
    {
        let url = self.build_url(path)?;

        let mut request = self.client.request(method, url);
        if let Some(token) = bearer_token {
            request = request.header("Authorization", token);
        }
        if let Some(payload) = body {
            request = request.json(payload);
        }

        let response = request.send()?;
        if response.status().is_success() {
            if response.status() == StatusCode::NO_CONTENT {
                let empty = serde_json::from_str("{}")?;
                return Ok(empty);
            }
            return Ok(response.json()?);
        }

        let status = response.status();
        let api_error = response.json::<ApiErrorResponse>().ok();
        Err(AppError::Api {
            status,
            code: api_error.as_ref().map(|item| item.code.clone()),
            message: api_error
                .map(|item| item.message)
                .unwrap_or_else(|| format!("request failed with status {status}")),
        })
    }
}

pub struct LoginBootstrap {
    pub session: Session,
    pub conversations: Vec<ConversationSummary>,
    pub contacts: Vec<Contact>,
    pub groups: Vec<Group>,
    pub settings: Vec<SettingRow>,
    pub status_text: String,
}

fn settings_rows(base_url: &Url, device_name: &str, settings: UserSettings) -> Vec<SettingRow> {
    let mut rows = vec![
        SettingRow {
            title: "HTTP API".to_string(),
            value: base_url.to_string(),
        },
        SettingRow {
            title: "Device".to_string(),
            value: device_name.to_string(),
        },
        SettingRow {
            title: "Message notifications".to_string(),
            value: enabled_label(settings.message_notifications_enabled),
        },
        SettingRow {
            title: "Desktop notifications".to_string(),
            value: enabled_label(settings.desktop_notifications_enabled),
        },
    ];

    if let Some(download_directory) = settings.download_directory {
        rows.push(SettingRow {
            title: "Download directory".to_string(),
            value: download_directory,
        });
    }

    rows
}

fn enabled_label(enabled: bool) -> String {
    if enabled {
        "enabled".to_string()
    } else {
        "disabled".to_string()
    }
}

#[derive(Clone, Serialize, Deserialize)]
pub struct LoginRequest {
    pub login: String,
    pub password: String,
    pub device_name: String,
}

#[derive(Clone, Serialize, Deserialize)]
pub struct SendTextMessageRequest {
    pub client_msg_id: String,
    pub text: String,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiErrorResponse {
    code: String,
    message: String,
}

#[derive(Clone, Debug, Deserialize)]
struct EmptyResponse {}

#[derive(Clone, Debug, Deserialize)]
struct AuthSession {
    tokens: AuthTokens,
}

#[derive(Clone, Debug, Deserialize)]
struct AuthTokens {
    access_token: String,
}

#[derive(Clone, Debug, Deserialize)]
struct UserProfile {
    user_id: String,
    display_name: String,
}

#[derive(Clone, Debug, Deserialize)]
struct ListConversationsResponse {
    items: Vec<ApiConversation>,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiConversation {
    conversation_id: String,
    title: String,
    peer: Option<ApiConversationPeer>,
    last_message: Option<ApiMessage>,
    unread_count: u32,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiConversationPeer {
    display_name: String,
}

#[derive(Clone, Debug, Deserialize)]
struct ListMessagesResponse {
    items: Vec<ApiMessage>,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiMessage {
    message_id: String,
    conversation_id: String,
    sender_id: String,
    text: Option<String>,
    sent_at: DateTime<Utc>,
    delivery_status: String,
}

#[derive(Clone, Debug, Deserialize)]
struct ListContactsResponse {
    items: Vec<ApiContact>,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiContact {
    user_id: String,
    display_name: String,
}

#[derive(Clone, Debug, Deserialize)]
struct ListGroupsResponse {
    items: Vec<ApiGroup>,
}

#[derive(Clone, Debug, Deserialize)]
struct ApiGroup {
    group_id: String,
    name: String,
    member_count: usize,
}

#[derive(Clone, Debug, Deserialize)]
struct UserSettings {
    message_notifications_enabled: bool,
    desktop_notifications_enabled: bool,
    download_directory: Option<String>,
}

impl From<ApiConversation> for ConversationSummary {
    fn from(value: ApiConversation) -> Self {
        let preview = value
            .last_message
            .as_ref()
            .and_then(|message| message.text.clone())
            .unwrap_or_else(|| "No messages yet.".to_string());
        let updated_at_label = value
            .last_message
            .as_ref()
            .map(|message| format_timestamp(message.sent_at))
            .unwrap_or_else(|| "new".to_string());

        Self {
            id: value.conversation_id,
            title: value.title,
            preview,
            unread_count: value.unread_count,
            updated_at_label,
            peer_name: value.peer.map(|peer| peer.display_name),
        }
    }
}

impl Message {
    fn from_api(
        value: ApiMessage,
        current_user_id: &str,
        current_display_name: &str,
        peer_name: Option<&str>,
    ) -> Self {
        let outgoing = value.sender_id == current_user_id;
        let sender_name = if outgoing {
            current_display_name.to_string()
        } else {
            peer_name.unwrap_or("Peer").to_string()
        };

        Self {
            id: value.message_id,
            conversation_id: value.conversation_id,
            sender_name,
            text: value.text.unwrap_or_default(),
            direction: if outgoing {
                MessageDirection::Outgoing
            } else {
                MessageDirection::Incoming
            },
            delivery: match value.delivery_status.as_str() {
                "persisted" | "sent" => MessageDelivery::Sent,
                "failed" => MessageDelivery::Failed,
                _ => MessageDelivery::Sending,
            },
            sent_at_label: format_timestamp(value.sent_at),
            sent_at_millis: value.sent_at.timestamp_millis(),
        }
    }
}

impl From<ApiMessage> for Message {
    fn from(value: ApiMessage) -> Self {
        Message::from_api(value, "", "You", None)
    }
}

impl From<ApiContact> for Contact {
    fn from(value: ApiContact) -> Self {
        Self {
            id: value.user_id,
            display_name: value.display_name,
            status_label: "Contact".to_string(),
        }
    }
}

impl From<ApiGroup> for Group {
    fn from(value: ApiGroup) -> Self {
        Self {
            id: value.group_id,
            title: value.name,
            member_count: value.member_count,
        }
    }
}

fn format_timestamp(value: DateTime<Utc>) -> String {
    value.with_timezone(&Local).format("%H:%M").to_string()
}
