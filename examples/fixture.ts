// Encode synthetic provider events without opening a network connection.
export function events(...frames: object[]) {
  const body = frames.map((frame) => "data: " + JSON.stringify(frame) + "\n\n").join("")
  return new Response(body, { headers: { "content-type": "text/event-stream" } })
}
