// Run from the repository root. Pass --live to make a billable request.
use std::env;
use std::io::{self, Write};
use std::process::{Command, Stdio};

fn main() -> io::Result<()> {
    let mut turn = Command::new("node");
    turn.arg("test/consumer/bridge/turn.ts")
        .env_clear()
        .env("PATH", env::var_os("PATH").unwrap_or_default());
    if env::args().nth(1).as_deref() == Some("--live") {
        turn.arg("--live");
        for key in ["MODEL", "OPENAI_API_KEY"] {
            if let Some(value) = env::var_os(key) {
                turn.env(key, value);
            }
        }
    }

    let mut child = turn.stdin(Stdio::piped()).stdout(Stdio::piped()).spawn()?;
    child
        .stdin
        .take()
        .unwrap()
        .write_all(b"What is a merge base?")?;
    let answer = child.wait_with_output()?;
    if !answer.status.success() {
        return Err(io::Error::other("turn failed"));
    }
    io::stdout().write_all(&answer.stdout)
}
