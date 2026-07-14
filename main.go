package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

// ---------- data types ----------

// APIResponse — the JSON payload every client sees.
type APIResponse struct {
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

// HiddenMetadata — data only custom-aware clients can extract.
type HiddenMetadata struct {
	ServerID    string `json:"server_id"`
	BuildHash   string `json:"build_hash"`
	Environment string `json:"environment"`
	Region      string `json:"region"`
	Debug       bool   `json:"debug"`
}

// ---------- entry point ----------

func main() {
	if len(os.Args) < 2 {
		printUsage()
	}

	switch os.Args[1] {
	case "server":
		runServer()
	case "client":
		runClient()
	case "demo":
		runDemo()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		printUsage()
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "Usage: zstd-stego <command>")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Commands:")
	fmt.Fprintln(os.Stderr, "  server [addr]  Start HTTP server (default :8080)")
	fmt.Fprintln(os.Stderr, "  client [url]   Custom client that extracts hidden data (default http://localhost:8080)")
	fmt.Fprintln(os.Stderr, "  demo           Offline demo — no HTTP needed")
	os.Exit(1)
}

// ===================================================================
//  SERVER
// ===================================================================

func runServer() {
	addr := ":8080"
	if len(os.Args) > 2 {
		addr = os.Args[2]
	}

	http.HandleFunc("/", handleIndex)
	http.HandleFunc("/api/data", handleAPIData)

	fmt.Printf("🚀 ZSTD Stego Server on %s\n", addr)
	fmt.Println("   Normal client  → sees JSON payload only")
	fmt.Println("   Custom client  → sees JSON payload + hidden metadata")
	fmt.Println()
	log.Fatal(http.ListenAndServe(addr, nil))
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "ZSTD Steganographic Encoding Demo")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "GET /api/data        → plain JSON (normal client)")
	fmt.Fprintln(w, "GET /api/data?raw=1  → raw zstd stream with hidden data in skippable frames")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Use ./zstd-stego client <url> to extract hidden data.")
}

func handleAPIData(w http.ResponseWriter, r *http.Request) {
	// --- build payload ---
	resp := APIResponse{
		Status:    "ok",
		Message:   "Hello from zstd-stego server!",
		Timestamp: time.Now(),
	}

	// ?raw=1 or Accept-Encoding: zstd → return raw zstd stream with hidden data
	wantRaw := r.URL.Query().Get("raw") == "1"

	if !wantRaw {
		// Fallback: plain JSON for browsers / normal clients
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(resp)
		return
	}

	// --- build hidden metadata ---
	hidden := HiddenMetadata{
		ServerID:    "srv-prod-07",
		BuildHash:   "c0ffee1e-deadbeef",
		Environment: "production",
		Region:      "us-west-2",
		Debug:       false,
	}

	payloadJSON, _ := json.Marshal(resp)
	hiddenJSON, _ := json.Marshal(hidden)

	// --- encode: [skippable(hidden)] [zstd(payload)] ---
	encoded, err := stegoEncode(payloadJSON, [][]byte{hiddenJSON})
	if err != nil {
		http.Error(w, "encode error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Stego", "zstd-skippable")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(encoded)))
	w.Write(encoded)
}

// ===================================================================
//  CLIENT (custom-aware)
// ===================================================================

func runClient() {
	baseURL := "http://localhost:8080"
	if len(os.Args) > 2 {
		baseURL = os.Args[2]
	}

	req, err := http.NewRequest("GET", baseURL+"/api/data?raw=1", nil)
	if err != nil {
		log.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalf("read body: %v", err)
	}

	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Println("  🔍 Custom Client — Full Decoder")
	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Printf("  HTTP %d %s\n", resp.StatusCode, resp.Status)
	fmt.Printf("  Content-Type:   %s\n", resp.Header.Get("Content-Type"))
	fmt.Printf("  X-Stego:        %s\n", resp.Header.Get("X-Stego"))
	fmt.Printf("  Content-Length: %d bytes\n", resp.ContentLength)
	fmt.Printf("  Raw body:       %d bytes\n", len(rawBody))
	fmt.Println()

	// peek at first magic
	if len(rawBody) >= 4 {
		magic := binary.LittleEndian.Uint32(rawBody[:4])
		tag := "normal zstd frame"
		if isSkippableMagic(magic) {
			tag = "🟢 SKIPPABLE FRAME — hidden data detected!"
		}
		fmt.Printf("  Stream starts with: 0x%08X → %s\n", magic, tag)
		fmt.Println()
	}

	// decode
	payload, hidden, err := stegoDecodeFull(rawBody)
	if err != nil {
		log.Fatalf("full decode: %v", err)
	}

	// show payload
	fmt.Println("── Visible Payload (all clients see this) ──")
	var apiResp APIResponse
	json.Unmarshal(payload, &apiResp)
	pretty, _ := json.MarshalIndent(apiResp, "  ", "  ")
	fmt.Printf("  %s\n", pretty)
	fmt.Println()

	// show hidden data
	for i, h := range hidden {
		fmt.Printf("── Hidden #%d (only custom clients see this) ──\n", i+1)
		pretty, _ := json.MarshalIndent(json.RawMessage(h), "  ", "  ")
		fmt.Printf("  %s\n", pretty)
		fmt.Println()
	}

	fmt.Println("═══════════════════════════════════════════════════════")
}

// ===================================================================
//  OFFLINE DEMO (no HTTP)
// ===================================================================

func runDemo() {
	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Println("  ZSTD Steganographic Encoding — Offline Demo")
	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Println()

	// --- prepare data ---
	resp := APIResponse{
		Status:    "ok",
		Message:   "Hello from the server!",
		Timestamp: time.Now(),
	}
	payloadJSON, _ := json.Marshal(resp)

	hidden1 := HiddenMetadata{
		ServerID:    "srv-prod-07",
		BuildHash:   "c0ffee1e-deadbeef",
		Environment: "production",
		Region:      "us-west-2",
		Debug:       false,
	}
	hidden1JSON, _ := json.Marshal(hidden1)

	hidden2JSON := []byte(`{"secret":"the cake is a lie","flag":"CTF{zstd_stego_poc}"}`)

	// --- encode ---
	fmt.Printf("Payload size: %d bytes\n", len(payloadJSON))
	fmt.Printf("Hidden #1:    %d bytes\n", len(hidden1JSON))
	fmt.Printf("Hidden #2:    %d bytes\n", len(hidden2JSON))
	fmt.Println()

	encoded, err := stegoEncode(payloadJSON, [][]byte{hidden1JSON, hidden2JSON})
	if err != nil {
		log.Fatalf("encode: %v", err)
	}
	fmt.Printf("Encoded stream: %d bytes\n", len(encoded))

	// hex dump
	fmt.Println("  Hex dump (first 96 bytes):")
	for i := 0; i < 96 && i < len(encoded); i += 16 {
		end := i + 16
		if end > len(encoded) {
			end = len(encoded)
		}
		hex := ""
		for j := i; j < end; j++ {
			hex += fmt.Sprintf("%02X ", encoded[j])
		}
		fmt.Printf("    %04X: %s\n", i, hex)
	}

	// annotate frames
	if len(encoded) >= 4 {
		magic := binary.LittleEndian.Uint32(encoded[:4])
		if isSkippableMagic(magic) {
			fsize := binary.LittleEndian.Uint32(encoded[4:8])
			fmt.Printf("\n  Frame 1: Skippable 0x%08X  size=%d  → hidden data\n", magic, fsize)
		}
	}
	if len(encoded) > 8 {
		// find first normal frame after skippable
		offset := 8 + int(binary.LittleEndian.Uint32(encoded[4:8]))
		if offset < len(encoded)-8 {
			magic2 := binary.LittleEndian.Uint32(encoded[offset : offset+4])
			if isSkippableMagic(magic2) {
				fsize2 := binary.LittleEndian.Uint32(encoded[offset+4 : offset+8])
				fmt.Printf("  Frame 2: Skippable 0x%08X  size=%d  → hidden data\n", magic2, fsize2)
				offset += 8 + int(fsize2)
			}
			if offset < len(encoded)-4 {
				magic3 := binary.LittleEndian.Uint32(encoded[offset : offset+4])
				fmt.Printf("  Frame 3: Normal    0x%08X  → zstd-compressed payload\n", magic3)
			}
		}
	}
	fmt.Println()

	// --- decode as normal client ---
	fmt.Println("── 📦 Normal Client (standard zstd decoder) ──")
	normalPayload, err := stegoDecodeNormal(encoded)
	if err != nil {
		log.Fatalf("normal decode: %v", err)
	}
	var normalResp APIResponse
	json.Unmarshal(normalPayload, &normalResp)
	pretty, _ := json.MarshalIndent(normalResp, "  ", "  ")
	fmt.Printf("  %s\n", pretty)
	fmt.Println("  ℹ️  Skippable frames silently ignored ✓")
	fmt.Println()

	// --- decode as custom client ---
	fmt.Println("── 🕵️ Custom Client (full decoder) ──")
	payload, hidden, err := stegoDecodeFull(encoded)
	if err != nil {
		log.Fatalf("full decode: %v", err)
	}

	var fullResp APIResponse
	json.Unmarshal(payload, &fullResp)
	pretty, _ = json.MarshalIndent(fullResp, "  ", "  ")
	fmt.Println("  Normal payload:")
	fmt.Printf("    %s\n", pretty)

	for i, h := range hidden {
		fmt.Printf("  Hidden chunk #%d: %s\n", i+1, string(h))
	}
	fmt.Println()

	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Println("  ✅ Concept verified!")
	fmt.Println("  • Standard decoder → only sees the JSON payload")
	fmt.Println("  • Custom decoder   → sees payload + hidden data")
	fmt.Println("═══════════════════════════════════════════════════════")
}
