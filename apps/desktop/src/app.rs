use std::rc::Rc;
use std::sync::{Arc, Mutex};
use std::thread;

use slint::{ComponentHandle, ModelRc, SharedString, VecModel};

use crate::api::ApiClient;
use crate::config::AppConfig;
use crate::error::AppError;
use crate::persistence::Persistence;
use crate::state::{AppState, MessageDelivery, MessageDirection, Screen};
use crate::ui::{
    AppWindow, ConversationItem, GroupItem, MessageItem, NavItem, SettingItem, SimpleRow,
};

pub struct AppController {
    ui: AppWindow,
    state: Arc<Mutex<AppState>>,
    config: AppConfig,
    api: ApiClient,
    persistence: Persistence,
}

struct ViewState {
    logged_in: bool,
    status_text: String,
    session_label: String,
    active_screen: String,
    active_conversation_id: String,
    active_conversation_title: String,
    active_conversation_subtitle: String,
    login_email: String,
    composer_text: String,
    nav_items: Vec<NavItem>,
    conversations: Vec<ConversationItem>,
    messages: Vec<MessageItem>,
    contacts: Vec<SimpleRow>,
    groups: Vec<GroupItem>,
    settings: Vec<SettingItem>,
}

impl AppController {
    pub fn new() -> Result<Self, AppError> {
        let config = AppConfig::load()?;
        let api = ApiClient::new(&config.api_base_url)?;
        let persistence = Persistence::open(&config.db_path)?;
        persistence.seed_scaffold_data(&config)?;

        let state = Arc::new(Mutex::new(AppState::bootstrap(config.device_id.clone())));
        {
            let mut snapshot = state.lock().expect("app state mutex poisoned");
            snapshot.settings = persistence.settings_rows(&config)?;
            snapshot.status_text = format!(
                "Desktop shell ready. Data dir: {}",
                config.data_dir.display()
            );
        }

        let ui = AppWindow::new()?;
        let controller = Self {
            ui,
            state,
            config,
            api,
            persistence,
        };
        controller.bind_callbacks();
        controller.render();
        Ok(controller)
    }

    pub fn run(self) -> Result<(), AppError> {
        self.ui.run()?;
        Ok(())
    }

    fn bind_callbacks(&self) {
        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        let api = self.api.clone();
        let device_name = self
            .state
            .lock()
            .expect("app state mutex poisoned")
            .device_id
            .clone();
        self.ui.on_request_login(move |login, password| {
            let generation = {
                let mut snapshot = state.lock().expect("app state mutex poisoned");
                snapshot.auth_generation += 1;
                snapshot.remember_login_name(login.as_str());
                snapshot.status_text = "Signing in...".to_string();
                snapshot.auth_generation
            };
            render_on_ui(&ui_handle, &state);

            let ui_handle = ui_handle.clone();
            let state = Arc::clone(&state);
            let api = api.clone();
            let device_name = device_name.clone();
            let login = login.to_string();
            let mut password = password.to_string();
            thread::spawn(move || {
                let result = api.login_and_bootstrap(&login, &password, &device_name);
                clear_secret(&mut password);

                let mut snapshot = state.lock().expect("app state mutex poisoned");
                if snapshot.auth_generation != generation {
                    return;
                }

                match result {
                    Ok(bootstrap) => {
                        snapshot.finish_login(
                            bootstrap.session,
                            bootstrap.conversations,
                            bootstrap.contacts,
                            bootstrap.groups,
                            bootstrap.settings,
                            bootstrap.status_text,
                        );
                    }
                    Err(err) => {
                        snapshot.status_text = err.to_string();
                    }
                }
                drop(snapshot);
                render_on_ui(&ui_handle, &state);
            });
        });

        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        let api = self.api.clone();
        let settings_fallback = self.persistence_settings();
        self.ui.on_request_logout(move || {
            let (generation, token) = {
                let mut snapshot = state.lock().expect("app state mutex poisoned");
                snapshot.auth_generation += 1;
                let generation = snapshot.auth_generation;
                let token = snapshot
                    .session
                    .as_ref()
                    .map(|session| format!("Bearer {}", session.access_token));
                let local_status = if token.is_some() {
                    "Signing out...".to_string()
                } else {
                    "Signed out locally.".to_string()
                };
                snapshot.logout(settings_fallback.clone(), local_status);
                (generation, token)
            };
            render_on_ui(&ui_handle, &state);

            let Some(mut token) = token else {
                return;
            };

            let ui_handle = ui_handle.clone();
            let state = Arc::clone(&state);
            let api = api.clone();
            thread::spawn(move || {
                let status_text = match api.logout(&token) {
                    Ok(()) => "Signed out from the server session.".to_string(),
                    Err(err) => format!("Signed out locally. Server logout failed: {}", err),
                };
                clear_secret(&mut token);

                let mut snapshot = state.lock().expect("app state mutex poisoned");
                if snapshot.auth_generation != generation || snapshot.logged_in {
                    return;
                }
                snapshot.status_text = status_text;
                drop(snapshot);
                render_on_ui(&ui_handle, &state);
            });
        });

        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        self.ui.on_select_screen(move |key| {
            state
                .lock()
                .expect("app state mutex poisoned")
                .select_screen(Screen::from_key(key.as_str()));
            render_on_ui(&ui_handle, &state);
        });

        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        let api = self.api.clone();
        self.ui.on_select_conversation(move |conversation_id| {
            let conversation_id = conversation_id.to_string();
            let payload = {
                let mut snapshot = state.lock().expect("app state mutex poisoned");
                let bearer = snapshot
                    .session
                    .as_ref()
                    .map(|item| format!("Bearer {}", item.access_token));
                let current_user_id = snapshot
                    .session
                    .as_ref()
                    .map(|item| item.user_id.clone())
                    .unwrap_or_default();
                let current_display_name = snapshot
                    .session
                    .as_ref()
                    .map(|item| item.display_name.clone())
                    .unwrap_or_else(|| "You".to_string());
                let peer_name = snapshot
                    .conversations
                    .iter()
                    .find(|item| item.id == conversation_id)
                    .and_then(|item| item.peer_name.clone());
                let request_id = snapshot.begin_conversation_request(&conversation_id);
                let payload = (
                    snapshot.auth_generation,
                    request_id,
                    bearer,
                    current_user_id,
                    current_display_name,
                    peer_name,
                );
                snapshot.select_conversation(&conversation_id);
                payload
            };
            render_on_ui(&ui_handle, &state);

            let (auth_generation, request_id, bearer, current_user_id, current_display_name, peer_name) = payload;
            let Some(bearer) = bearer else {
                return;
            };

            let ui_handle = ui_handle.clone();
            let state = Arc::clone(&state);
            let api = api.clone();
            thread::spawn(move || {
                let result = api.fetch_messages(
                    &bearer,
                    &conversation_id,
                    &current_user_id,
                    &current_display_name,
                    peer_name.as_deref(),
                );

                let mut snapshot = state.lock().expect("app state mutex poisoned");
                if snapshot.auth_generation != auth_generation
                    || !snapshot.logged_in
                    || snapshot.active_conversation_id.as_deref() != Some(conversation_id.as_str())
                    || !snapshot.is_current_conversation_request(&conversation_id, request_id)
                {
                    return;
                }
                match result {
                    Ok(messages) => {
                        snapshot.set_messages(&conversation_id, messages);
                    }
                    Err(err) => {
                        snapshot.status_text = err.to_string();
                    }
                }
                drop(snapshot);
                render_on_ui(&ui_handle, &state);
            });
        });

        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        self.ui.on_composer_edited(move |text| {
            state
                .lock()
                .expect("app state mutex poisoned")
                .remember_composer_text(text.as_str());
            render_on_ui(&ui_handle, &state);
        });

        let ui_handle = self.ui.as_weak();
        let state = Arc::clone(&self.state);
        let api = self.api.clone();
        self.ui.on_send_message(move |text| {
            let text = text.to_string();
            let payload = {
                let mut snapshot = state.lock().expect("app state mutex poisoned");
                snapshot.remember_composer_text(&text);
                let conversation_id = snapshot.active_conversation_id.clone();
                let composer_revision = snapshot.composer_revision;
                let session_fields = snapshot.session.as_ref().map(|session| {
                    (
                        snapshot.auth_generation,
                        format!("Bearer {}", session.access_token),
                        session.user_id.clone(),
                        session.display_name.clone(),
                    )
                });

                match (session_fields, conversation_id) {
                    (Some((generation, bearer, user_id, display_name)), Some(conversation_id)) => {
                        if !snapshot.clear_composer_text_if_revision_matches(composer_revision) {
                            snapshot.status_text = "Draft changed before send; try again.".to_string();
                            None
                        } else {
                            Some((
                                generation,
                                bearer,
                                user_id,
                                display_name,
                                conversation_id,
                                text.clone(),
                                composer_revision + 1,
                            ))
                        }
                    }
                    _ => {
                        if snapshot.active_conversation_id.is_none() {
                            snapshot.status_text = "select a conversation first".to_string();
                        }
                        None
                    }
                }
            };

            let Some((
                generation,
                bearer,
                user_id,
                display_name,
                conversation_id,
                composer_text,
                cleared_revision,
            )) = payload else {
                render_on_ui(&ui_handle, &state);
                return;
            };

            state.lock().expect("app state mutex poisoned").status_text =
                "Sending message...".to_string();
            render_on_ui(&ui_handle, &state);

            let ui_handle = ui_handle.clone();
            let state = Arc::clone(&state);
            let api = api.clone();
            thread::spawn(move || {
                let result = api.send_text_message(
                    &bearer,
                    &conversation_id,
                    &text,
                    &user_id,
                    &display_name,
                );

                let mut snapshot = state.lock().expect("app state mutex poisoned");
                if snapshot.auth_generation != generation || !snapshot.logged_in {
                    return;
                }
                match result {
                    Ok(message) => {
                        snapshot.upsert_message(message);
                        if snapshot.active_conversation_id.as_deref() == Some(conversation_id.as_str()) {
                            snapshot.status_text = "Message sent to the server.".to_string();
                        }
                    }
                    Err(err) => {
                        snapshot.restore_composer_text_if_revision_matches(cleared_revision, &composer_text);
                        if snapshot.active_conversation_id.as_deref() == Some(conversation_id.as_str()) {
                            snapshot.status_text = err.to_string();
                        }
                    }
                }
                drop(snapshot);
                render_on_ui(&ui_handle, &state);
            });
        });
    }

    fn render(&self) {
        let snapshot = {
            let state = self.state.lock().expect("app state mutex poisoned");
            build_view_state(&state)
        };
        render_view(&self.ui, snapshot);
    }

    fn persistence_settings(&self) -> Vec<crate::state::SettingRow> {
        self.persistence
            .settings_rows(&self.config)
            .unwrap_or_default()
    }
}

fn render_on_ui(ui_handle: &slint::Weak<AppWindow>, state: &Arc<Mutex<AppState>>) {
    let snapshot = {
        let state = state.lock().expect("app state mutex poisoned");
        build_view_state(&state)
    };
    let ui_handle = ui_handle.clone();
    let _ = ui_handle.upgrade_in_event_loop(move |ui| {
        render_view(&ui, snapshot);
    });
}

fn build_view_state(state: &AppState) -> ViewState {
    let session_label = state
        .session
        .as_ref()
        .map(|session| format!("{} · {}", session.display_name, session.login))
        .unwrap_or_else(|| "Guest session".to_string());

    let active_conversation_title = state
        .active_conversation()
        .map(|conversation| conversation.title.clone())
        .unwrap_or_else(|| "No conversation selected".to_string());
    let active_conversation_subtitle = state
        .active_conversation()
        .map(|conversation| conversation.preview.clone())
        .unwrap_or_else(|| "Pick a conversation to load messages from the server.".to_string());

    let nav_items: Vec<NavItem> = [
        (Screen::Conversations, "Conversations", "Chats and recent activity"),
        (Screen::Contacts, "Contacts", "Friends and requests"),
        (Screen::Groups, "Groups", "Shared rooms and membership"),
        (Screen::Settings, "Settings", "Profile, config, and device state"),
    ]
    .into_iter()
    .map(|(screen, title, subtitle)| NavItem {
        key: screen.as_key().into(),
        title: title.into(),
        subtitle: subtitle.into(),
        selected: state.current_screen == screen,
    })
    .collect();

    let conversations: Vec<ConversationItem> = state
        .conversations
        .iter()
        .map(|conversation| ConversationItem {
            id: conversation.id.clone().into(),
            title: conversation.title.clone().into(),
            preview: conversation.preview.clone().into(),
            meta: conversation.updated_at_label.clone().into(),
            unread: if conversation.unread_count == 0 {
                SharedString::from("")
            } else {
                conversation.unread_count.to_string().into()
            },
            selected: state
                .active_conversation_id
                .as_ref()
                .map(|id| id == &conversation.id)
                .unwrap_or(false),
        })
        .collect();

    let messages: Vec<MessageItem> = state
        .active_messages()
        .into_iter()
        .map(|message| {
            let delivery = match message.delivery {
                MessageDelivery::Sending => "sending",
                MessageDelivery::Sent => "sent",
                MessageDelivery::Failed => "failed",
            };
            let author = match message.direction {
                MessageDirection::Incoming => message.sender_name,
                MessageDirection::Outgoing => format!("{} (you)", message.sender_name),
            };
            MessageItem {
                author: author.into(),
                body: message.text.into(),
                meta: format!("{} · {}", message.sent_at_label, delivery).into(),
                outgoing: matches!(message.direction, MessageDirection::Outgoing),
            }
        })
        .collect();

    let contacts: Vec<SimpleRow> = state
        .contacts
        .iter()
        .map(|contact| SimpleRow {
            title: contact.display_name.clone().into(),
            subtitle: format!("{} · {}", contact.status_label, contact.id).into(),
        })
        .collect();

    let groups: Vec<GroupItem> = state
        .groups
        .iter()
        .map(|group| GroupItem {
            title: group.title.clone().into(),
            subtitle: format!("{} members · {}", group.member_count, group.id).into(),
        })
        .collect();

    let settings: Vec<SettingItem> = state
        .settings
        .iter()
        .map(|item| SettingItem {
            title: item.title.clone().into(),
            value: item.value.clone().into(),
        })
        .collect();

    ViewState {
        logged_in: state.logged_in,
        status_text: state.status_text.clone(),
        session_label,
        active_screen: state.current_screen.as_key().to_string(),
        active_conversation_id: state.active_conversation_id.clone().unwrap_or_default(),
        active_conversation_title,
        active_conversation_subtitle,
        login_email: state.login_name.clone(),
        composer_text: state.composer_text.clone(),
        nav_items,
        conversations,
        messages,
        contacts,
        groups,
        settings,
    }
}

fn render_view(ui: &AppWindow, state: ViewState) {
    ui.set_logged_in(state.logged_in);
    ui.set_status_text(state.status_text.into());
    ui.set_session_label(state.session_label.into());
    ui.set_nav_items(ModelRc::from(Rc::new(VecModel::from(state.nav_items))));
    ui.set_conversations(ModelRc::from(Rc::new(VecModel::from(state.conversations))));
    ui.set_messages(ModelRc::from(Rc::new(VecModel::from(state.messages))));
    ui.set_contacts(ModelRc::from(Rc::new(VecModel::from(state.contacts))));
    ui.set_groups(ModelRc::from(Rc::new(VecModel::from(state.groups))));
    ui.set_settings(ModelRc::from(Rc::new(VecModel::from(state.settings))));
    ui.set_active_screen(state.active_screen.into());
    ui.set_active_conversation_title(state.active_conversation_title.into());
    ui.set_active_conversation_subtitle(state.active_conversation_subtitle.into());
    ui.set_active_conversation_id(state.active_conversation_id.into());
    ui.set_login_email(state.login_email.into());
    ui.set_login_password("".into());
    ui.set_composer_text(state.composer_text.into());
}

fn clear_secret(secret: &mut String) {
    unsafe {
        secret.as_mut_vec().fill(0);
    }
    secret.clear();
}
