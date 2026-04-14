use std::collections::HashMap;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Screen {
    Conversations,
    Contacts,
    Groups,
    Settings,
}

impl Screen {
    pub fn as_key(self) -> &'static str {
        match self {
            Screen::Conversations => "conversations",
            Screen::Contacts => "contacts",
            Screen::Groups => "groups",
            Screen::Settings => "settings",
        }
    }

    pub fn from_key(key: &str) -> Self {
        match key {
            "contacts" => Screen::Contacts,
            "groups" => Screen::Groups,
            "settings" => Screen::Settings,
            _ => Screen::Conversations,
        }
    }
}

#[derive(Clone, Debug)]
pub struct Session {
    pub user_id: String,
    pub login: String,
    pub display_name: String,
    pub access_token: String,
}

#[derive(Clone, Debug)]
pub struct ConversationSummary {
    pub id: String,
    pub title: String,
    pub preview: String,
    pub unread_count: u32,
    pub updated_at_label: String,
    pub peer_name: Option<String>,
}

#[derive(Clone, Debug)]
pub enum MessageDirection {
    Incoming,
    Outgoing,
}

#[derive(Clone, Debug)]
pub enum MessageDelivery {
    Sending,
    Sent,
    Failed,
}

#[derive(Clone, Debug)]
pub struct Message {
    pub id: String,
    pub conversation_id: String,
    pub sender_name: String,
    pub text: String,
    pub direction: MessageDirection,
    pub delivery: MessageDelivery,
    pub sent_at_label: String,
    pub sent_at_millis: i64,
}

#[derive(Clone, Debug)]
pub struct Contact {
    pub id: String,
    pub display_name: String,
    pub status_label: String,
}

#[derive(Clone, Debug)]
pub struct Group {
    pub id: String,
    pub title: String,
    pub member_count: usize,
}

#[derive(Clone, Debug)]
pub struct SettingRow {
    pub title: String,
    pub value: String,
}

#[derive(Clone, Debug)]
pub struct AppState {
    pub device_id: String,
    pub logged_in: bool,
    pub current_screen: Screen,
    pub status_text: String,
    pub login_name: String,
    pub composer_text: String,
    pub composer_revision: u64,
    pub auth_generation: u64,
    pub conversation_request_generation: u64,
    pub conversation_request_ids: HashMap<String, u64>,
    pub session: Option<Session>,
    pub conversations: Vec<ConversationSummary>,
    pub active_conversation_id: Option<String>,
    pub messages_by_conversation: HashMap<String, Vec<Message>>,
    pub contacts: Vec<Contact>,
    pub groups: Vec<Group>,
    pub settings: Vec<SettingRow>,
}

impl AppState {
    pub fn bootstrap(device_id: String) -> Self {
        Self {
            device_id,
            logged_in: false,
            current_screen: Screen::Conversations,
            status_text: "Sign in to continue.".to_string(),
            login_name: String::new(),
            composer_text: String::new(),
            composer_revision: 0,
            auth_generation: 0,
            conversation_request_generation: 0,
            conversation_request_ids: HashMap::new(),
            session: None,
            active_conversation_id: None,
            conversations: Vec::new(),
            messages_by_conversation: HashMap::new(),
            contacts: Vec::new(),
            groups: Vec::new(),
            settings: Vec::new(),
        }
    }

    pub fn remember_login_name(&mut self, login: &str) {
        self.login_name = login.trim().to_string();
    }

    pub fn finish_login(
        &mut self,
        session: Session,
        conversations: Vec<ConversationSummary>,
        contacts: Vec<Contact>,
        groups: Vec<Group>,
        settings: Vec<SettingRow>,
        status_text: String,
    ) {
        self.logged_in = true;
        self.current_screen = Screen::Conversations;
        self.login_name = session.login.clone();
        self.composer_text.clear();
        self.session = Some(session);
        self.contacts = contacts;
        self.groups = groups;
        self.settings = settings;
        self.messages_by_conversation.clear();
        self.conversation_request_ids.clear();
        self.set_conversations(conversations);
        self.status_text = status_text;
    }

    pub fn logout(&mut self, settings: Vec<SettingRow>, status_text: String) {
        self.logged_in = false;
        self.current_screen = Screen::Conversations;
        self.login_name.clear();
        self.session = None;
        self.composer_text.clear();
        self.conversations.clear();
        self.active_conversation_id = None;
        self.messages_by_conversation.clear();
        self.conversation_request_ids.clear();
        self.contacts.clear();
        self.groups.clear();
        self.settings = settings;
        self.status_text = status_text;
    }

    pub fn set_conversations(&mut self, conversations: Vec<ConversationSummary>) {
        let previous_active = self.active_conversation_id.clone();
        self.conversations = conversations;
        self.active_conversation_id = previous_active
            .filter(|active| self.conversations.iter().any(|item| &item.id == active))
            .or_else(|| self.conversations.first().map(|item| item.id.clone()));
    }

    pub fn remember_composer_text(&mut self, text: &str) {
        self.composer_revision += 1;
        self.composer_text = text.to_string();
    }

    pub fn clear_composer_text_if_revision_matches(&mut self, revision: u64) -> bool {
        if self.composer_revision == revision {
            self.composer_revision += 1;
            self.composer_text.clear();
            return true;
        }
        false
    }

    pub fn restore_composer_text_if_revision_matches(&mut self, revision: u64, text: &str) -> bool {
        if self.composer_revision == revision {
            self.composer_revision += 1;
            self.composer_text = text.to_string();
            return true;
        }
        false
    }

    pub fn begin_conversation_request(&mut self, conversation_id: &str) -> u64 {
        self.conversation_request_generation += 1;
        let request_id = self.conversation_request_generation;
        self.conversation_request_ids
            .insert(conversation_id.to_string(), request_id);
        request_id
    }

    pub fn is_current_conversation_request(&self, conversation_id: &str, request_id: u64) -> bool {
        self.conversation_request_ids.get(conversation_id) == Some(&request_id)
    }

    pub fn set_messages(&mut self, conversation_id: &str, messages: Vec<Message>) {
        self.messages_by_conversation
            .insert(conversation_id.to_string(), messages);
    }

    pub fn upsert_message(&mut self, message: Message) {
        let conversation_id = message.conversation_id.clone();
        let entry = self
            .messages_by_conversation
            .entry(conversation_id.clone())
            .or_default();

        if let Some(existing) = entry.iter_mut().find(|item| item.id == message.id) {
            *existing = message;
        } else {
            entry.push(message);
        }

        entry.sort_by(|left, right| {
            left.sent_at_millis
                .cmp(&right.sent_at_millis)
                .then_with(|| left.id.cmp(&right.id))
        });

        if let Some(summary) = self.conversations.iter_mut().find(|item| item.id == conversation_id) {
            if let Some(last_message) = entry.last() {
                summary.preview = last_message.text.clone();
                summary.updated_at_label = last_message.sent_at_label.clone();
            }
        }
    }

    pub fn select_screen(&mut self, screen: Screen) {
        self.current_screen = screen;
        self.status_text = match screen {
            Screen::Conversations => "Conversation list is synced from the server.".to_string(),
            Screen::Contacts => "Contacts are loaded from the server.".to_string(),
            Screen::Groups => "Groups are loaded from the server.".to_string(),
            Screen::Settings => format!("Settings include server and local runtime values for {}.", self.device_id),
        };
    }

    pub fn select_conversation(&mut self, conversation_id: &str) {
        self.active_conversation_id = Some(conversation_id.to_string());
        if let Some(item) = self.conversations.iter_mut().find(|item| item.id == conversation_id) {
            item.unread_count = 0;
            self.status_text = format!("Opened conversation {}.", item.title);
        }
    }

    pub fn active_conversation(&self) -> Option<&ConversationSummary> {
        let active_id = self.active_conversation_id.as_ref()?;
        self.conversations.iter().find(|item| &item.id == active_id)
    }

    pub fn active_messages(&self) -> Vec<Message> {
        self.active_conversation_id
            .as_ref()
            .and_then(|id| self.messages_by_conversation.get(id))
            .cloned()
            .unwrap_or_default()
    }
}
