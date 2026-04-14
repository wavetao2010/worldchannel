mod api;
mod app;
mod config;
mod error;
mod persistence;
mod state;
mod ui;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    app::AppController::new()?.run()?;
    Ok(())
}
