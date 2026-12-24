//! The catalog, costs, budgets and discovery, held to the fixture every client runs.

mod common;

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use ai::http::{Method, Response};
use ai::models::{
    Catalog, Cost, Filter, Requirements, SOURCE, TokenLimits, TokenNeed, discover,
    load as load_catalog,
};
use ai::{Endpoint, Error, Key, Limits, Reply, Timeout};
use common::{load, stalled, transport};
use serde_json::{Value, json};

fn needs(json: &Value) -> Requirements {
    let (flag, count) = (
        |name: &str| json[name] == true,
        |name: &str| json[name].as_u64().unwrap_or(0),
    );
    Requirements {
        tools: flag("tools"),
        structured: flag("structured"),
        reasoning: flag("reasoning"),
        context: count("context"),
        input: count("input"),
        output: count("output"),
    }
}

fn names(row: &Value) -> Vec<String> {
    serde_json::from_value(row.clone()).unwrap()
}

fn endpoint<F, Fut>(f: F) -> Endpoint
where
    F: Fn(ai::http::Request) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Result<Response, ai::BoxError>> + Send + 'static,
{
    Endpoint {
        base_url: "https://example.invalid/v1".into(),
        transport: transport(f),
        ..Default::default()
    }
}

#[test]
fn portable_catalog() {
    let f = load("catalog");
    let catalog = Catalog::parse(&f["catalog"].to_string()).unwrap();
    assert_eq!(
        serde_json::to_value(&catalog).unwrap(),
        f["catalog"],
        "a catalog must serialize back to its document"
    );
    for c in f["find"].as_array().unwrap() {
        let name = c["name"].as_str().unwrap();
        match catalog.find(name) {
            Ok(model) => {
                assert_eq!(
                    serde_json::to_value(&model).unwrap(),
                    c["model"],
                    "find {name}"
                );
                // A stored model reads back as it was.
                let stored: ai::models::Model =
                    serde_json::from_str(&serde_json::to_string(&model).unwrap()).unwrap();
                assert_eq!(
                    serde_json::to_value(&stored).unwrap(),
                    c["model"],
                    "stored {name}"
                );
            }
            Err(error) => assert!(
                c["rejected"] == true && matches!(error, Error::Config(_)),
                "find {name}: {error}"
            ),
        }
    }
    for c in f["list"].as_array().unwrap() {
        let filter = Filter {
            needs: needs(&c["filter"]),
            provider: c["filter"]["provider"].as_str().unwrap_or_default().into(),
            protocol: c["filter"].get("protocol").map(common::protocol),
        };
        let found: Vec<String> = catalog
            .list(&filter)
            .unwrap()
            .iter()
            .map(|m| format!("{}/{}", m.provider, m.id))
            .collect();
        assert_eq!(found, names(&c["models"]), "list {}", c["filter"]);
    }
    for c in f["unsupported"].as_array().unwrap() {
        let model = catalog.find(c["model"].as_str().unwrap()).unwrap();
        assert_eq!(
            model.unsupported(&needs(&c["needs"])).unwrap(),
            names(&c["reasons"]),
            "unsupported {c}"
        );
    }
    for c in f["invalid"].as_array().unwrap() {
        assert!(
            Catalog::parse(&c["catalog"].to_string()).is_err(),
            "accepted a catalog with {}",
            c["name"]
        );
    }
    let close = |a: f64, b: f64| (a - b).abs() <= 1e-12 * a.abs().max(b.abs());
    for c in f["cost"].as_array().unwrap() {
        let model = catalog.find(c["model"].as_str().unwrap()).unwrap();
        let mut reply = json!({"text": "", "calls": [], "message": {"role": "assistant", "text": "", "calls": []}, "outcome": "text"});
        if !c["usage"].is_null() {
            reply["usage"] = c["usage"].clone();
        }
        let reply: Reply = serde_json::from_value(reply).unwrap();
        let (got, want) = (
            model.cost(&reply),
            serde_json::from_value::<Option<Cost>>(c["cost"].clone()).unwrap(),
        );
        let same = match (got, want) {
            (Some(got), Some(want)) => [
                (got.input, want.input),
                (got.output, want.output),
                (got.cached, want.cached),
                (got.cache_write, want.cache_write),
                (got.total, want.total),
            ]
            .iter()
            .all(|(a, b)| close(*a, *b)),
            (None, None) => true,
            _ => false,
        };
        assert!(same, "cost {c}: {got:?}");
    }
    for c in f["budget"].as_array().unwrap() {
        let rejected = c["rejected"] == true;
        // A negative count has no place in the types, so it is rejected before the budget.
        let read = (
            serde_json::from_value::<Option<TokenLimits>>(c["limits"].clone()),
            serde_json::from_value::<TokenNeed>(c["need"].clone()),
        );
        let (Ok(limits), Ok(need)) = read else {
            assert!(rejected, "budget {c}");
            continue;
        };
        match limits.unwrap_or_default().budget(&need) {
            Ok(budget) => assert!(
                !rejected && serde_json::to_value(&budget).unwrap() == c["budget"],
                "budget {c}: {budget:?}"
            ),
            Err(_) => assert!(rejected, "budget {c}"),
        }
    }
    let over = TokenLimits {
        context: Some(1 << 60),
        ..Default::default()
    };
    assert!(
        over.budget(&TokenNeed::default()).is_err(),
        "accepted a limit beyond the safe range"
    );
}

#[tokio::test]
async fn portable_discovery() {
    for c in load("catalog")["discover"].as_array().unwrap() {
        let body = c["body"].as_str().unwrap().to_string();
        let mut server = endpoint(move |request| {
            assert_eq!(
                (
                    request.method,
                    request.url.as_str(),
                    request.header("authorization")
                ),
                (Method::Get, "https://example.invalid/v1/models", None)
            );
            let response = Response::new(200, body.clone());
            async move { Ok(response) }
        });
        server.base_url.push('/');
        match discover(server).await {
            Ok(list) => assert_eq!(
                serde_json::to_value(&list).unwrap(),
                c["discovery"],
                "discover {}",
                c["name"]
            ),
            Err(error) => assert!(
                c["rejected"] == true && error.code() == "invalid_model_list",
                "discover {}: {error:?}",
                c["name"]
            ),
        }
    }
}

#[tokio::test]
async fn discovery_refuses_unsafe_destinations_before_a_key() {
    for url in [
        "http://example.invalid",
        "https://example.invalid/v1?x=1",
        "https://example.invalid/v1#x",
        "https://me@example.invalid",
        " https://example.invalid",
        "",
    ] {
        let key = Key::supply(|_| async { panic!("credential lookup") });
        let server = Endpoint {
            base_url: url.into(),
            key,
            transport: transport(|_| async { panic!("request sent") }),
            ..Default::default()
        };
        assert!(discover(server).await.is_err(), "accepted {url:?}");
    }
}

#[tokio::test]
async fn discovery_renews_once_on_the_same_endpoint() {
    let seen = Arc::new(Mutex::new(Vec::new()));
    let sink = seen.clone();
    let mut server = endpoint(move |request| {
        sink.lock()
            .unwrap()
            .push(request.header("authorization").unwrap().to_string());
        async { Ok(Response::new(401, "private")) }
    });
    server.key =
        Key::supply(|renew| async move { Ok(if renew { "renewed" } else { "first" }.to_string()) });
    let error = discover(server).await.unwrap_err();
    assert!(
        error.status() == 401 && !format!("{error} {error:?}").contains("private"),
        "{error:?}"
    );
    assert_eq!(*seen.lock().unwrap(), ["Bearer first", "Bearer renewed"]);
}

#[tokio::test]
async fn discovery_bounds_the_body_and_its_deadlines() {
    let dropped = Arc::new(AtomicBool::new(false));
    let flag = dropped.clone();
    let mut server = endpoint(move |_| {
        let response = stalled("{\"data\":", &flag);
        async move { Ok(response) }
    });
    server.limits = Limits {
        response: 4,
        ..Default::default()
    };
    assert_eq!(
        discover(server.clone()).await.unwrap_err().code(),
        "response_limit"
    );
    (server.limits.response, server.timeout.idle) = (64, Some(Duration::from_millis(20)));
    assert_eq!(
        discover(server.clone()).await.unwrap_err().code(),
        "idle_timeout"
    );
    assert!(
        dropped.load(Ordering::SeqCst),
        "the stalled response was kept open"
    );
    let mut silent = endpoint(|_| std::future::pending());
    silent.timeout = Timeout {
        first_byte: Some(Duration::from_millis(20)),
        ..Default::default()
    };
    assert_eq!(
        discover(silent.clone()).await.unwrap_err().code(),
        "first_byte_timeout"
    );
    silent.timeout = Timeout::total(Duration::from_millis(20));
    assert!(matches!(discover(silent).await, Err(Error::Deadline)));
    let garbled = endpoint(|_| async { Ok(Response::new(200, [0xff])) });
    assert_eq!(discover(garbled).await.unwrap_err().code(), "invalid_json");
    let marked =
        endpoint(|_| async { Ok(Response::new(200, "\u{feff}{\"data\":[{\"id\":\"a\"}]}")) });
    assert_eq!(
        discover(marked).await.unwrap().models.len(),
        1,
        "a byte order mark hid the list"
    );
}

#[tokio::test]
async fn load_fetches_only_the_public_source() {
    let document = load("catalog")["catalog"].to_string();
    for status in [200, 503] {
        let document = document.clone();
        let source = transport(move |request| {
            assert_eq!(
                (request.url.as_str(), request.header("authorization")),
                (SOURCE, None)
            );
            let response = Response::new(status, document.clone());
            async move { Ok(response) }
        });
        match load_catalog(source).await {
            Ok(catalog) => assert!(status == 200 && catalog.find("openai/gpt-small").is_ok()),
            Err(error) => assert!(
                status == 503 && error.status() == 503 && !error.to_string().contains("gpt"),
                "{error:?}"
            ),
        }
    }
}
