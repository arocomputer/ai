//! The default transport, against a real socket on loopback.

mod common;

use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use ai::{Options, Outcome, Protocol, StreamEvent, Timeout};
use common::hello;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};

/// Reads one request and returns its head and body.
async fn request(socket: &mut TcpStream) -> (String, String) {
    let mut data = Vec::new();
    let mut buffer = [0; 4096];
    loop {
        let n = socket.read(&mut buffer).await.unwrap();
        data.extend_from_slice(&buffer[..n]);
        let text = String::from_utf8_lossy(&data).into_owned();
        if let Some((head, body)) = text.split_once("\r\n\r\n") {
            let length = head.lines().find_map(|line| {
                line.to_ascii_lowercase()
                    .strip_prefix("content-length: ")
                    .map(|n| n.parse::<usize>().unwrap())
            });
            if n == 0 || body.len() >= length.unwrap_or(0) {
                return (head.to_string(), body.to_string());
            }
        }
        assert!(n > 0, "the request ended early");
    }
}

/// Serves each connection with `respond`, and counts them.
async fn serve<F, Fut>(respond: F) -> (String, Arc<AtomicUsize>)
where
    F: Fn(TcpStream, String, String) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = ()> + Send + 'static,
{
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let root = format!("http://{}/v1", listener.local_addr().unwrap());
    let hits = Arc::new(AtomicUsize::new(0));
    let count = hits.clone();
    tokio::spawn(async move {
        loop {
            let (mut socket, _) = listener.accept().await.unwrap();
            let (head, body) = request(&mut socket).await;
            count.fetch_add(1, Ordering::SeqCst);
            tokio::spawn(respond(socket, head, body));
        }
    });
    (root, hits)
}

fn client(root: String, timeout: Timeout) -> ai::Client {
    let options = Options {
        key: "k".into(),
        base_url: root,
        protocol: Some(Protocol::Chat),
        timeout,
        ..Default::default()
    };
    ai::connect("custom/fixture", options).unwrap()
}

#[tokio::test]
async fn a_turn_streams_over_a_real_connection_and_sends_only_what_it_should() {
    let (root, _) = serve(|mut socket, head, body| async move {
        let head = head.to_ascii_lowercase();
        assert!(head.starts_with("post /v1/chat/completions http/1.1"), "{head}");
        for line in [
            "authorization: bearer k",
            "content-type: application/json",
            "accept: text/event-stream",
            "user-agent: arocomputer-ai",
        ] {
            assert!(head.contains(line), "missing {line} in {head}");
        }
        assert!(!head.contains("cookie") && body.contains("\"stream\":true"), "{head} {body}");
        socket
            .write_all(b"HTTP/1.1 200 OK\r\ncontent-type: text/event-stream\r\ntransfer-encoding: chunked\r\nx-request-id: req-1\r\n\r\n")
            .await
            .unwrap();
        let events = [
            "{\"choices\":[{\"delta\":{\"content\":\"Port \"}}]}",
            "{\"choices\":[{\"delta\":{\"content\":\"4173\"},\"finish_reason\":\"stop\"}]}",
            "[DONE]",
        ];
        for event in events {
            let frame = format!("data: {event}\n\n");
            socket
                .write_all(format!("{:x}\r\n{frame}\r\n", frame.len()).as_bytes())
                .await
                .unwrap();
            socket.flush().await.unwrap();
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        socket.write_all(b"0\r\n\r\n").await.unwrap();
    })
    .await;
    let mut stream = client(root, Timeout::default()).stream(hello());
    let mut events = Vec::new();
    while let Some(event) = stream.next().await {
        events.push(event.unwrap());
    }
    // Text arrives while the response is still open, in more than one piece.
    let Some(StreamEvent::Reply(reply)) = events.pop() else {
        panic!("no reply")
    };
    assert!(events.len() >= 2, "{events:?}");
    assert_eq!(
        (
            reply.text.as_str(),
            reply.outcome,
            reply.request_id.as_deref()
        ),
        ("Port 4173", Outcome::Text, Some("req-1"))
    );
}

#[tokio::test]
async fn redirects_are_not_followed() {
    let (root, hits) = serve(|mut socket, _, _| async move {
        socket
            .write_all(b"HTTP/1.1 307 Temporary Redirect\r\nlocation: /elsewhere\r\ncontent-length: 0\r\n\r\n")
            .await
            .unwrap();
    })
    .await;
    let error = client(root, Timeout::default())
        .generate(hello())
        .await
        .unwrap_err();
    assert_eq!((error.status(), hits.load(Ordering::SeqCst)), (307, 1));
}

#[tokio::test]
async fn a_stalled_connection_ends_at_the_idle_deadline_and_an_absent_server_is_a_local_failure() {
    let (root, _) = serve(|mut socket, _, _| async move {
        socket
            .write_all(b"HTTP/1.1 200 OK\r\ntransfer-encoding: chunked\r\n\r\n8\r\n: ping\n\n\r\n")
            .await
            .unwrap();
        tokio::time::sleep(Duration::from_secs(30)).await;
    })
    .await;
    let timeout = Timeout {
        idle: Some(Duration::from_millis(50)),
        ..Default::default()
    };
    assert_eq!(
        client(root, timeout)
            .generate(hello())
            .await
            .unwrap_err()
            .code(),
        "idle_timeout"
    );
    let closed = TcpListener::bind("127.0.0.1:0")
        .await
        .unwrap()
        .local_addr()
        .unwrap();
    let error = client(format!("http://{closed}/v1"), Timeout::default())
        .generate(hello())
        .await
        .unwrap_err();
    assert_eq!(
        (error.status(), error.to_string()),
        (0, format!("cannot reach {closed}"))
    );
}
