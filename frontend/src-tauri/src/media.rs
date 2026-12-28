//! WebView media elements cannot attach a Bearer header. Map only indexed
//! file IDs to authenticated, bounded Range reads. Never expose token URLs.
use crate::span::{endpoint, range, MAX};
use serde_json::Value;
use tauri::http::{Request, Response};
fn reject(code: u16) -> Option<Response<Vec<u8>>> {
    Response::builder()
        .status(code)
        .header("Cache-Control", "no-store")
        .body(Vec::new())
        .ok()
}
pub async fn serve(info: Value, r: Request<Vec<u8>>) -> Option<Response<Vec<u8>>> {
    let head = r.method() == "HEAD";
    if !head && r.method() != "GET" {
        return reject(405);
    }
    let Some(route) = r.uri().path().strip_prefix('/').and_then(endpoint) else {
        return reject(404);
    };
    let span = if head {
        "bytes=0-0".to_owned()
    } else {
        if r.headers().get_all("range").iter().count() > 1 {
            return reject(416);
        }
        let Some(span) = range(r.headers().get("range").map(|v| v.to_str().unwrap_or(""))) else {
            return reject(416);
        };
        span
    };
    let url = format!("{}/{}", info["baseUrl"].as_str()?, route);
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
    if resp.status() == 416 {
        return reject(416);
    }
    if resp.status() != 206 {
        return None;
    }
    let kind = resp.headers().get("content-type")?.to_str().ok()?;
    if !kind.starts_with("video/") && !kind.starts_with("audio/") {
        return None;
    }
    let content_range = resp.headers().get("content-range")?.to_str().ok()?;
    if head {
        let size = content_range
            .strip_prefix("bytes 0-0/")?
            .parse::<u64>()
            .ok()?;
        return Response::builder()
            .status(200)
            .header("Content-Type", kind)
            .header("Content-Length", size)
            .header("Cache-Control", "no-store")
            .header("Accept-Ranges", "bytes")
            .body(Vec::new())
            .ok();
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
