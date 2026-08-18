package main

import (
	"time"

	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// portctl is a command-line control and query interface for the port
// operations service. It communicates with the running daemon via HTTP.
func main() {
	addr := flag.String("addr", "http://localhost:46043", "service address")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		printUsage()
		os.Exit(1)
	}

	cmd := args[0]
	switch cmd {
	case "health":
		checkHealth(*addr)
	case "arrivals":
		listArrivals(*addr)
	case "bills":
		listBills(*addr)
	case "tariffs":
		listTariffs(*addr)
	case "measurements":
		listMeasurements(*addr)
	case "audit":
		queryAudit(*addr)
	case "subscribe":
		subscribe(*addr)
	case "generate-bill":
		if len(args) < 4 {
			fmt.Fprintln(os.Stderr, "usage: portctl generate-bill <ship> <voyage> <operator_id>")
			os.Exit(1)
		}
		generateBill(*addr, args[1], args[2], args[3])
	case "confirm-bill":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: portctl confirm-bill <bill_id> <confirmed_by>")
			os.Exit(1)
		}
		confirmBill(*addr, args[1], args[2])
	case "batch":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: portctl batch <period>")
			os.Exit(1)
		}
		runBatch(*addr, args[1])
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`portctl - port operations control CLI

Usage:
  portctl [flags] <command> [args]

Commands:
  health              Check service health
  arrivals            List arrival declarations
  bills                List bills
  tariffs              List tariff versions
  measurements         List measurements
  audit                Query audit log
  subscribe            Subscribe to event stream
  generate-bill        Generate a bill for a ship/voyage
  confirm-bill         Confirm a bill
  batch                Run batch billing for a period

Flags:
  -addr string         Service address (default "http://localhost:46043")`)
}

func checkHealth(addr string) {
	resp, err := http.Get(addr + "/healthz")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("Status: %d\n%s\n", resp.StatusCode, string(body))
}

func listArrivals(addr string) {
	getAndPrint(addr + "/api/v1/arrivals")
}

func listBills(addr string) {
	getAndPrint(addr + "/api/v1/bills")
}

func listTariffs(addr string) {
	getAndPrint(addr + "/api/v1/tariffs")
}

func listMeasurements(addr string) {
	getAndPrint(addr + "/api/v1/measurements")
}

func queryAudit(addr string) {
	getAndPrint(addr + "/api/v1/audit")
}

func subscribe(addr string) {
	resp, err := http.Get(addr + "/api/v1/subscribe?client_id=portctl")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			os.Stdout.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
}

func generateBill(addr, ship, voyage, opID string) {
	body := map[string]string{
		"ship_name":        ship,
		"voyage_number":    voyage,
		"ship_operator_id": opID,
		"period":           time.Now().Format("2006-01"),
		"generated_by":     "portctl",
	}
	postAndPrint(addr+"/api/v1/bills/generate", body)
}

func confirmBill(addr, billID, confirmedBy string) {
	body := map[string]string{"confirmed_by": confirmedBy}
	postAndPrint(addr+"/api/v1/bills/"+billID+"/confirm", body)
}

func runBatch(addr, period string) {
	body := map[string]string{"period": period, "generated_by": "portctl"}
	postAndPrint(addr+"/api/v1/billing/batch", body)
}

func getAndPrint(url string) {
	resp, err := http.Get(url)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	prettyPrint(body)
}

func postAndPrint(url string, body any) {
	data, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	prettyPrint(respBody)
}

func prettyPrint(data []byte) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		fmt.Println(string(data))
		return
	}
	pretty, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Println(string(data))
		return
	}
	fmt.Println(string(pretty))
}

// Suppress unused import warning
var _ = strings.Builder{}
