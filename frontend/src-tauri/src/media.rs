//! WebView media elements cannot attach a Bearer header. Map only indexed
//! file IDs to authenticated, bounded Range reads. Never expose token URLs.
use serde_json::Value;
use tauri::http::{Request, Response};
const MAX: u64 = 4 * 1024 * 1024;
fn range(header: Option<&str>) -> Option<String> {
    let (start, end) = header
        .unwrap_or("bytes=0-")
        .strip_prefix("bytes=")?
        .split_once('-')?;
    let first = start.parse::<u64>().ok()?;
    let last = first.checked_add(MAX - 1)?;
    let end = if end.is_empty() {
        last
    } else {
        end.parse::<u64>().ok()?.min(last)
    };
    (first <= end).then(|| format!("bytes={first}-{end}"))
}
pub async fn serve(info: Value, r: Request<Vec<u8>>) -> Option<Response<Vec<u8>>> {
    let id = r.uri().path().strip_prefix('/')?;
    if r.method() != "GET" || id.len() != 64 || !id.bytes().all(|b| b.is_ascii_hexdigit()) {
        return None;
    }
    let span = range(r.headers().get("range").and_then(|v| v.to_str().ok()))?;
    let url = format!("{}/files/{}/content", info["baseUrl"].as_str()?, id);
    let client = reqwest::Client::builder()
        .no_proxy()
        .redirect(reqwest::redirect::Policy::none())
        .timeout(std::time::Duration::from_secs(30))
        .build()
        .ok()?;
    let mut resp = client
        .get(url)
        .bearer_auth(info["token"].as_str()?)
        .header("Range", span)
        .send()
        .await
        .ok()?;
    if resp.status() != 206 {
        return None;
    }
    let kind = resp.headers().get("content-type")?.to_str().ok()?;
    if !kind.starts_with("video/") && !kind.starts_with("audio/") {
        return None;
    }
    let mut out = Response::builder()
        .status(206)
        .header("Content-Type", kind)
        .header("Cache-Control", "no-store")
        .header("Accept-Ranges", "bytes")
        .header("Content-Range", resp.headers().get("content-range")?);
    let mut body = Vec::new();
    while let Some(chunk) = resp.chunk().await.ok()? {
        if body.len() + chunk.len() > MAX as usize {
            return None;
        }
        body.extend_from_slice(&chunk)
    }
    out = out.header("Content-Length", body.len());
    out.body(body).ok()
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn seek() {
        assert_eq!(range(Some("bytes=2-3")).unwrap(), "bytes=2-3");
        assert_eq!(range(None).unwrap(), "bytes=0-4194303");
        assert!(range(Some("bytes=9-2")).is_none());
        assert!(range(Some("bytes=1-3,6-9")).is_none());
    }
}
