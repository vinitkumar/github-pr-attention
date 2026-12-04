//! Typed calls to the repository's GitHub client. Call these on a background thread.
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use std::ffi::{CStr, CString, c_char};

unsafe extern "C" {
    fn AttentionRequest(input: *const c_char) -> *mut c_char;
    fn AttentionRelease(result: *mut c_char);
}

#[derive(Clone, Copy, Debug, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub(super) enum Reason {
    #[serde(rename = "review requested")]
    Review,
    Assigned,
    Mentioned,
    Authored,
}

impl Reason {
    pub(super) const ALL: [Self; 4] = [
        Self::Review,
        Self::Assigned,
        Self::Mentioned,
        Self::Authored,
    ];

    pub(super) fn label(self) -> &'static str {
        match self {
            Self::Review => "Review requested",
            Self::Assigned => "Assigned",
            Self::Mentioned => "Mentioned",
            Self::Authored => "Authored",
        }
    }
}

#[derive(Clone, Deserialize)]
#[serde(rename_all = "PascalCase")]
pub(super) struct Pull {
    #[serde(rename = "ID")]
    pub id: u64,
    pub owner: String,
    pub repo: String,
    pub number: u64,
    pub title: String,
    pub author: String,
    pub reasons: Vec<Reason>,
    pub updated_at: String,
    #[serde(rename = "URL")]
    pub url: String,
}

impl Pull {
    pub(super) fn reference(&self) -> String {
        format!("{}/{} #{}", self.owner, self.repo, self.number)
    }

    pub(super) fn matches(&self, reason: Option<Reason>, search: &str) -> bool {
        if reason.is_some_and(|r| !self.reasons.contains(&r)) {
            return false;
        }
        let text = format!("{} {} @{}", self.reference(), self.title, self.author).to_lowercase();
        search.split_whitespace().all(|word| text.contains(word))
    }
}

#[derive(Deserialize)]
#[serde(rename_all = "PascalCase")]
pub(super) struct Detail {
    pub state: String,
    pub draft: bool,
    pub head_ref: String,
    pub base_ref: String,
    #[serde(rename = "HeadSHA")]
    pub head_sha: String,
    pub additions: usize,
    pub deletions: usize,
    pub changed_files: usize,
    pub body: String,
    #[serde(skip)]
    pub description_html: String,
    #[serde(rename = "CIStatus")]
    pub ci: Checks,
}

#[derive(Deserialize)]
#[serde(rename_all = "PascalCase")]
pub(super) struct Checks {
    pub summary: String,
    pub state: String,
    pub checks: Option<Vec<Check>>,
}

#[derive(Deserialize)]
#[serde(rename_all = "PascalCase")]
pub(super) struct Check {
    pub name: String,
    pub status: String,
    pub conclusion: String,
}

#[derive(Deserialize)]
#[serde(rename_all = "PascalCase")]
pub(super) struct File {
    pub filename: String,
    pub status: String,
    pub additions: usize,
    pub deletions: usize,
    pub patch: String,
}

#[derive(Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub(super) enum Action {
    Comment,
    Approve,
    Changes,
    Merge,
    Close,
}

impl Action {
    pub(super) fn label(self) -> &'static str {
        match self {
            Self::Comment => "Comment",
            Self::Approve => "Approve",
            Self::Changes => "Request changes",
            Self::Merge => "Squash merge",
            Self::Close => "Close PR",
        }
    }

    pub(super) fn needs_text(self) -> bool {
        matches!(self, Self::Changes | Self::Comment)
    }

    pub(super) fn accepts_text(self) -> bool {
        self.needs_text() || self == Self::Approve
    }
}

#[derive(Serialize)]
#[serde(untagged)]
enum Operation {
    Read(&'static str),
    Write(Action),
}

#[derive(Serialize)]
struct Request<'a> {
    operation: Operation,
    owner: &'a str,
    repo: &'a str,
    number: u64,
    body: &'a str,
    head: &'a str,
}

pub(super) fn auto_update() -> Result<String, String> {
    call(&serde_json::json!({"operation": "auto_update"}))
}

pub(super) fn inbox() -> Result<Vec<Pull>, String> {
    call(&serde_json::json!({"operation": "inbox"}))
}

pub(super) fn detail(pr: &Pull) -> Result<Detail, String> {
    let mut detail: Detail = send(pr, Operation::Read("detail"), "", "")?;
    // Convert Markdown once off the UI thread. The default compiler escapes raw HTML.
    detail.description_html =
        markdown::to_html_with_options(&detail.body, &markdown::Options::gfm())
            .unwrap_or_else(|_| markdown::to_html(&detail.body));
    Ok(detail)
}

pub(super) fn files(pr: &Pull) -> Result<Vec<File>, String> {
    send(pr, Operation::Read("files"), "", "")
}

pub(super) fn submit(pr: &Pull, action: Action, body: &str, head: &str) -> Result<(), String> {
    send(pr, Operation::Write(action), body, head)
}

fn send<T: DeserializeOwned>(
    pr: &Pull,
    operation: Operation,
    body: &str,
    head: &str,
) -> Result<T, String> {
    call(&Request {
        operation,
        owner: &pr.owner,
        repo: &pr.repo,
        number: pr.number,
        body,
        head,
    })
}

fn call<T: DeserializeOwned>(request: &impl Serialize) -> Result<T, String> {
    let json = serde_json::to_vec(request).map_err(|e| e.to_string())?;
    let input = CString::new(json).map_err(|e| e.to_string())?;
    // The bridge copies input synchronously and transfers one C string to this caller.
    let reply = unsafe {
        let ptr = AttentionRequest(input.as_ptr());
        if ptr.is_null() {
            return Err("GitHub client returned no response".into());
        }
        let bytes = CStr::from_ptr(ptr).to_bytes().to_owned();
        AttentionRelease(ptr);
        bytes
    };
    decode(&reply)
}

fn decode<T: DeserializeOwned>(bytes: &[u8]) -> Result<T, String> {
    #[derive(Deserialize)]
    struct Reply {
        error: Option<String>,
        data: serde_json::Value,
    }
    let reply: Reply = serde_json::from_slice(bytes).map_err(|e| e.to_string())?;
    if let Some(error) = reply.error {
        return Err(error);
    }
    serde_json::from_value(reply.data).map_err(|e| e.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn inbox_wire_and_filter() {
        let pulls: Vec<Pull> = decode(br##"{"data":[{"ID":2,"Owner":"org","Repo":"engine","Number":15,"Title":"Fix queue","Author":"sam","Reasons":["assigned","review requested"],"UpdatedAt":"2026-06-03T00:00:00Z","URL":"https://github.com/org/engine/pull/15"}]}"##).unwrap();
        assert!(pulls[0].matches(Some(Reason::Review), "#15 @sam"));
        assert!(pulls[0].matches(Some(Reason::Assigned), "queue org/engine"));
        assert!(!pulls[0].matches(Some(Reason::Authored), ""));
    }

    #[test]
    fn mutation_reply_and_api_error() {
        assert!(decode::<()>(br#"{"data":null}"#).is_ok());
        assert_eq!(
            decode::<()>(br#"{"data":null,"error":"head changed"}"#),
            Err("head changed".into())
        );
    }
}
