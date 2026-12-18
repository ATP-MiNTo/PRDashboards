//! Where the window may go. Pure: no network, no window, no state of its own.
//!
//! The page lives on `http://127.0.0.1:<port>` and nowhere else. Every other http or https address
//! is handed to the system browser, except during a sign-in: the window may follow the provider's
//! https pages (company SSO hops included) from the moment it asks the app for
//! `/oauth/<github|atlassian>/start` until it is back on the loopback origin.

use tauri::Url;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Decision {
    /// Load it in the window.
    Allow,
    /// Cancel it in the window and open it in the system browser.
    External,
    /// Cancel it and do nothing else (any scheme but http and https).
    Deny,
}

/// The address is on the app's own origin: `http`, host `127.0.0.1`, the app's port, no user or
/// password.
pub fn is_loopback(url: &Url, port: u16) -> bool {
    url.scheme() == "http"
        && url.host_str() == Some("127.0.0.1")
        && url.port() == Some(port)
        && url.username().is_empty()
        && url.password().is_none()
}

/// The address starts a sign-in: `/oauth/github/start` or `/oauth/atlassian/start` on the origin.
pub fn is_auth_start(url: &Url, port: u16) -> bool {
    is_loopback(url, port) && matches!(url.path(), "/oauth/github/start" | "/oauth/atlassian/start")
}

/// What to do with a navigation of the window. `in_auth` says a sign-in is under way.
pub fn decide(url: &Url, port: u16, in_auth: bool) -> Decision {
    if is_loopback(url, port) {
        return Decision::Allow;
    }
    match url.scheme() {
        "https" if in_auth => Decision::Allow,
        "http" | "https" => Decision::External,
        _ => Decision::Deny,
    }
}

/// Whether a sign-in is under way after this navigation: it starts at a sign-in start address and
/// ends on any other address of the origin.
pub fn next_auth(url: &Url, port: u16, in_auth: bool) -> bool {
    if is_auth_start(url, port) {
        true
    } else if is_loopback(url, port) {
        false
    } else {
        in_auth
    }
}

/// What to do with a request for a new window (`target=_blank`, `window.open`): the same rule as
/// a navigation, but the window itself is never created, and a sign-in does not follow it.
pub fn decide_new_window(url: &Url) -> Decision {
    match url.scheme() {
        "http" | "https" => Decision::External,
        _ => Decision::Deny,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const PORT: u16 = 4317;

    fn u(s: &str) -> Url {
        Url::parse(s).unwrap()
    }

    #[test]
    fn decide_table() {
        use Decision::*;
        let cases = [
            ("http://127.0.0.1:4317/", false, Allow),
            ("http://127.0.0.1:4317/auth/launch#t=x", false, Allow),
            ("http://127.0.0.1:4317/oauth/github/start", false, Allow),
            ("http://127.0.0.1:4317/", true, Allow),
            ("http://127.0.0.1:4318/", false, External),
            ("http://127.0.0.1/", false, External),
            ("http://localhost:4317/", false, External),
            ("https://127.0.0.1:4317/", false, External),
            ("http://user@127.0.0.1:4317/", false, External),
            ("http://user:pw@127.0.0.1:4317/", false, External),
            ("http://127.0.0.1.evil.test:4317/", false, External),
            ("https://github.com/o/r/pull/1", false, External),
            ("http://example.com/", false, External),
            ("https://github.com/login/oauth/authorize", true, Allow),
            ("https://sso.company.test/saml", true, Allow),
            ("http://example.com/", true, External),
            ("http://127.0.0.1:4318/", true, External),
            ("javascript:alert(1)", false, Deny),
            ("file:///etc/passwd", false, Deny),
            ("data:text/html,x", true, Deny),
            ("ftp://example.com/", false, Deny),
            ("mailto:a@b.test", false, Deny),
            ("tauri://localhost/", true, Deny),
            ("about:blank", false, Deny),
        ];
        for (url, in_auth, want) in cases {
            assert_eq!(decide(&u(url), PORT, in_auth), want, "{url} auth={in_auth}");
        }
    }

    #[test]
    fn auth_state_follows_the_start_and_the_return() {
        let start = u("http://127.0.0.1:4317/oauth/atlassian/start?x=1");
        let hop = u("https://id.atlassian.test/login");
        let back = u("http://127.0.0.1:4317/oauth/finish/?code=a");
        assert!(next_auth(&start, PORT, false));
        assert!(next_auth(&hop, PORT, true));
        assert!(!next_auth(&hop, PORT, false));
        assert!(!next_auth(&back, PORT, true));
        // Another origin, even on 127.0.0.1, never starts or ends a sign-in.
        let other = u("http://127.0.0.1:9/oauth/github/start");
        assert!(!next_auth(&other, PORT, false));
        assert!(next_auth(&other, PORT, true));
        // Other paths are not a start.
        for p in [
            "/oauth/github/callback",
            "/oauth/gitlab/start",
            "/oauth/github/start/x",
        ] {
            assert!(
                !is_auth_start(&u(&format!("http://127.0.0.1:4317{p}")), PORT),
                "{p}"
            );
        }
    }

    #[test]
    fn new_windows_open_in_the_browser_or_not_at_all() {
        use Decision::*;
        assert_eq!(
            decide_new_window(&u("https://github.com/o/r/pull/1")),
            External
        );
        assert_eq!(decide_new_window(&u("http://example.com/")), External);
        assert_eq!(decide_new_window(&u("http://127.0.0.1:4317/x")), External);
        for url in [
            "javascript:1",
            "file:///x",
            "data:text/plain,x",
            "mailto:a@b.test",
        ] {
            assert_eq!(decide_new_window(&u(url)), Deny, "{url}");
        }
    }
}
