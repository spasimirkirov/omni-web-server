// The desktop window of Omni Web Server. It shows the pages in ../web and
// passes their requests to the server (ows.exe), which does all the work and
// keeps running, with its tray icon, after the window is closed.
//
// The key of the server's API stays on this side: the pages never see it.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::io::Read;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::Mutex;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::Value;
use tauri::webview::PageLoadEvent;
use tauri::{AppHandle, Manager, State, WebviewWindow};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_opener::OpenerExt;
use tauri_plugin_window_state::StateFlags;

/// Where the server listens and the key it accepts, printed by "ows connect".
#[derive(Clone, Deserialize)]
struct Connection {
    base: String,
    token: String,
}

#[derive(Default)]
struct Server(Mutex<Option<Connection>>);

#[derive(Serialize)]
struct ApiError {
    /// The server cannot be reached (as opposed to: it refused the request).
    offline: bool,
    message: String,
}

impl ApiError {
    fn offline(message: impl Into<String>) -> Self {
        Self { offline: true, message: message.into() }
    }
    fn refused(message: impl Into<String>) -> Self {
        Self { offline: false, message: message.into() }
    }
}

/// ows sits next to this program. OMNI_OWS and OMNI_ROOT override it in development.
fn ows_command() -> Command {
    let name = if cfg!(windows) { "ows.exe" } else { "ows" };
    let program = std::env::var_os("OMNI_OWS").map(PathBuf::from).unwrap_or_else(|| {
        std::env::current_exe()
            .ok()
            .and_then(|p| p.parent().map(|d| d.join(name)))
            .filter(|p| p.exists())
            .unwrap_or_else(|| PathBuf::from(name))
    });
    let mut cmd = Command::new(program);
    if let Some(root) = std::env::var_os("OMNI_ROOT") {
        cmd.arg("--root").arg(root);
    }
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW
    }
    cmd
}

/// Asks ows for the running server; with start it is started when needed.
fn find_server(start: bool, window: isize) -> Result<Connection, String> {
    let mut cmd = ows_command();
    cmd.arg("connect").stdin(Stdio::null());
    if start {
        // The window that the administrator (UAC) prompt belongs to.
        cmd.arg("--window").arg(window.to_string());
    } else {
        cmd.arg("--no-start");
    }
    let out = cmd.output().map_err(|e| format!("cannot run ows: {e}"))?;
    if !out.status.success() {
        let text = String::from_utf8_lossy(&out.stderr);
        return Err(text.trim().trim_start_matches("error: ").to_string());
    }
    serde_json::from_slice(&out.stdout).map_err(|e| format!("unexpected answer from ows: {e}"))
}

fn send(c: &Connection, method: &str, path: &str, body: &Option<Value>) -> Result<ureq::Response, ureq::Error> {
    let req = ureq::request(method, &format!("{}{}", c.base, path))
        .set("X-Omni-Token", &c.token)
        .timeout(Duration::from_secs(300));
    match body {
        Some(v) => req.set("Content-Type", "application/json").send_string(&v.to_string()),
        None => req.call(),
    }
}

/// Sends a request. When the server was restarted since the last one (new key
/// or port), looks it up again and retries once.
fn request(server: &Server, method: &str, path: &str, body: Option<Value>) -> Result<ureq::Response, ApiError> {
    if !matches!(method, "GET" | "POST" | "PATCH" | "DELETE") || !path.starts_with("/api/") {
        return Err(ApiError::refused("invalid request"));
    }
    let known = server.0.lock().unwrap().clone();
    if let Some(c) = &known {
        match send(c, method, path, &body) {
            Ok(r) => return Ok(r),
            Err(ureq::Error::Status(401, _)) => {}
            Err(ureq::Error::Status(code, r)) => return Err(refusal(code, r)),
            // Only a refused connection is safe to repeat: the request never arrived.
            Err(ureq::Error::Transport(t)) if t.kind() == ureq::ErrorKind::ConnectionFailed => {}
            Err(e) => return Err(ApiError::offline(e.to_string())),
        }
    }
    let c = find_server(false, 0).map_err(ApiError::offline)?;
    *server.0.lock().unwrap() = Some(c.clone());
    match send(&c, method, path, &body) {
        Ok(r) => Ok(r),
        Err(ureq::Error::Status(code, r)) => Err(refusal(code, r)),
        Err(e) => Err(ApiError::offline(e.to_string())),
    }
}

fn refusal(code: u16, r: ureq::Response) -> ApiError {
    let text = r.into_string().unwrap_or_default();
    let message = serde_json::from_str::<Value>(&text)
        .ok()
        .and_then(|v| v["error"].as_str().map(str::to_string))
        .unwrap_or_else(|| format!("{code} {}", text.trim()));
    ApiError::refused(message)
}

/// Runs blocking work off the window's thread.
async fn blocking<T: Send + 'static>(f: impl FnOnce() -> T + Send + 'static) -> T {
    tauri::async_runtime::spawn_blocking(f).await.expect("background task failed")
}

#[tauri::command]
async fn connect(app: AppHandle, window: WebviewWindow) -> Result<(), String> {
    #[cfg(windows)]
    let handle = window.hwnd().map(|h| h.0 as isize).unwrap_or(0);
    #[cfg(not(windows))]
    let handle = {
        let _ = window;
        0
    };
    blocking(move || {
        let c = find_server(true, handle)?;
        *app.state::<Server>().0.lock().unwrap() = Some(c);
        Ok(())
    })
    .await
}

#[tauri::command]
async fn api(app: AppHandle, method: String, path: String, body: Option<Value>) -> Result<Value, ApiError> {
    blocking(move || {
        let r = request(&app.state::<Server>(), &method, &path, body)?;
        let text = r.into_string().map_err(|e| ApiError::offline(e.to_string()))?;
        serde_json::from_str(&text).map_err(|e| ApiError::refused(e.to_string()))
    })
    .await
}

/// Opens a web page in the default browser. Only http(s): never a file or program.
#[tauri::command]
fn open_external(app: AppHandle, url: String) -> Result<(), String> {
    if !url.starts_with("http://") && !url.starts_with("https://") {
        return Err("not a web address".into());
    }
    app.opener().open_url(url, None::<&str>).map_err(|e| e.to_string())
}

#[tauri::command]
async fn pick_folder(window: WebviewWindow, start: Option<String>) -> Option<String> {
    blocking(move || {
        let mut d = window.dialog().file().set_parent(&window);
        if let Some(s) = start.filter(|s| std::path::Path::new(s).is_dir()) {
            d = d.set_directory(s);
        }
        d.blocking_pick_folder().map(|p| p.to_string())
    })
    .await
}

/// Saves the local CA certificate where the user chooses; false when cancelled.
#[tauri::command]
async fn save_ca(window: WebviewWindow) -> Result<bool, String> {
    blocking(move || {
        let server: State<Server> = window.state();
        let r = request(&server, "GET", "/api/ssl/ca.crt", None).map_err(|e| e.message)?;
        let mut data = Vec::new();
        r.into_reader().read_to_end(&mut data).map_err(|e| e.to_string())?;
        let picked = window
            .dialog()
            .file()
            .set_parent(&window)
            .set_file_name("omni-ca.crt")
            .add_filter("Certificate", &["crt"])
            .blocking_save_file();
        let Some(path) = picked else { return Ok(false) };
        let path = path.into_path().map_err(|e| e.to_string())?;
        std::fs::write(path, data).map_err(|e| e.to_string())?;
        Ok(true)
    })
    .await
}

/// Closes the window when the server is quit (tray icon, "ows quit"). The
/// server answers this request only then: after a crash the window stays and
/// offers to start it again.
fn close_with_server(app: AppHandle) {
    loop {
        let known = app.state::<Server>().0.lock().unwrap().clone();
        if let Some(c) = known {
            let req = ureq::get(&format!("{}/api/quit/wait", c.base)).set("X-Omni-Token", &c.token);
            if req.call().is_ok() {
                return app.exit(0);
            }
        }
        std::thread::sleep(Duration::from_secs(1));
    }
}

#[tauri::command]
fn exit(app: AppHandle) {
    app.exit(0);
}

fn main() {
    tauri::Builder::default()
        // First, so that a second start only brings the open window forward.
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            if let Some(w) = app.get_webview_window("main") {
                let _ = w.unminimize();
                let _ = w.show();
                let _ = w.set_focus();
            }
        }))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(
            tauri_plugin_window_state::Builder::default()
                .with_state_flags(StateFlags::SIZE | StateFlags::POSITION | StateFlags::MAXIMIZED)
                .build(),
        )
        .manage(Server::default())
        .setup(|app| {
            let handle = app.handle().clone();
            std::thread::spawn(move || close_with_server(handle));
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![connect, api, open_external, pick_folder, save_ca, exit])
        // Shown once the page is there, so there is no white flash.
        .on_page_load(|webview, payload| {
            if payload.event() == PageLoadEvent::Finished {
                let _ = webview.window().show();
            }
        })
        .run(tauri::generate_context!())
        .expect("cannot open the Omni Web Server window");
}
