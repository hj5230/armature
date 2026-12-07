import http from "node:http";

const port = Number(process.env.PORT || 18101);
const notes = [
  { id: "1", text: "Armature keeps every service standard Connect/HTTP." },
];

const server = http.createServer((req, res) => {
  if (req.method === "GET" && req.url === "/healthz") {
    res.writeHead(200, { "Content-Type": "text/plain" });
    res.end("ok\n");
    return;
  }
  if (req.method === "POST" && req.url === "/notes.v1.NotesService/List") {
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(
      JSON.stringify({
        notes,
        caller: req.headers["x-access-email"] || "",
      }),
    );
    return;
  }
  if (req.method === "POST" && req.url === "/notes.v1.NotesService/Create") {
    let raw = "";
    req.on("data", (chunk) => {
      raw += chunk;
    });
    req.on("end", () => {
      const body = raw ? JSON.parse(raw) : {};
      const item = {
        id: String(notes.length + 1),
        text: String(body.text || "").trim() || "(untitled note)",
      };
      notes.push(item);
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ note: item }));
    });
    return;
  }
  res.writeHead(404);
  res.end("not found\n");
});

server.listen(port, "127.0.0.1", () => {
  console.log(`notes listening on http://127.0.0.1:${port}`);
});
