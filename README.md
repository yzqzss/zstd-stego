# ZSTD Steganographic Encoding PoC

Embed hidden data in ZSTD skippable frames alongside normal compressed JSON.

**How it works:**
1. Server encodes: `[skippable frame (hidden data)] [normal zstd frame (JSON payload)]`
2. Standard zstd decoders (browsers, curl, `zstd -d`) silently skip `0x184D2A50`-magic frames → only see the JSON
3. Custom clients parse the stream manually → extract both payload and hidden chunks

**Usage:**
```bash
go build -o zstd-stego .

# Offline demo (no network)
./zstd-stego demo

# HTTP server
./zstd-stego server :8080

# Custom-aware client
./zstd-stego client http://localhost:8080

# Cloudflare Worker deployment
cd worker/
wrangler deploy
```

**Cloudflare Worker:** Deployed version serves the same API at `/api/data`, returning zstd-encoded responses with hidden metadata in skippable frames.
