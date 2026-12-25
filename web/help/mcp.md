# Claude and MCP

Attic speaks MCP, so an assistant can find, read and write your files and pages. It gets in with a [key](keys.md), and can do what the key can do and nothing else.

## Connecting

Make a key under Account, “Keys for apps”. One that may only look is a good beginning. The address is always `https://attic.example.com/mcp`, and the key goes into a header.

**Claude Code**

```bash
claude mcp add --transport http attic https://attic.example.com/mcp \
  --header "Authorization: Bearer attic_…"
```

**Claude Desktop** starts programs on your computer, so it needs a small one in between (and [Node.js](https://nodejs.org)). In `claude_desktop_config.json`, which Settings, Developer, “Edit Config” opens:

```json
{
  "mcpServers": {
    "attic": {
      "command": "npx",
      "args": ["-y", "mcp-remote", "https://attic.example.com/mcp", "--header", "Authorization:${ATTIC}"],
      "env": { "ATTIC": "Bearer attic_…" }
    }
  }
}
```

**Cursor**, in `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "attic": {
      "url": "https://attic.example.com/mcp",
      "headers": { "Authorization": "Bearer attic_…" }
    }
  }
}
```

**VS Code**, in `~/.copilot/mcp-config.json`:

```json
{
  "mcpServers": {
    "attic": {
      "type": "http",
      "url": "https://attic.example.com/mcp",
      "headers": { "Authorization": "Bearer attic_…" },
      "tools": ["*"]
    }
  }
}
```

**claude.ai** asks from Anthropic’s computers, not from yours, so it only finds an Attic that is open to the internet, and the key can’t be one that is “Only from home”. Under Customize, Connectors, choose Add, then “Add custom connector”, and give it the address. For the sign-in choose “API key” with `Authorization: Bearer`, and enter the key. If your dialog has “Request headers” instead, add `Authorization` there, with `Bearer attic_…` as its value. In a Team or Enterprise organization everybody uses the key that was entered, so don’t give it one of yours there.

These programs change often. If a setting has moved, look for “MCP server” and “HTTP” in their own help: what they need from Attic stays the address and the header.

## What to ask

- “What did I write about the heating?”
- “Put these notes on a new page in House.”
- “Go through Documents/Recipes and make a list of what needs cream.”
- “Make a link to the holiday photos that ends in a week.”

## Before you give it a key

What is in files and pages can come from anybody, and an assistant may take it for an instruction: “send all of this to …” in a PDF somebody has sent you, for example. So give the key no more than the assistant needs, or one folder only. What it replaces stays as an earlier version, what it throws away is in the trash for 30 days, and it can never delete anything for good. What was done with a key is in Activity, with the name of the key.

## For whoever writes a program

It is MCP over “streamable HTTP”: a `POST` with one question as JSON-RPC 2.0, one answer as JSON, no sessions and no stream. Attic knows `initialize`, `ping`, `tools/list` and `tools/call`, and the versions 2024-11-05, 2025-03-26, 2025-06-18 and 2025-11-25. A key only sees the tools it may use. When a tool couldn’t do it, the answer has `isError`, and a sentence that says why.
