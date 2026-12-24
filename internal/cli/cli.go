package cli

import (
	"fmt"
	"os"
)

func Run(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printHelp()
		return 0
	}

	switch args[0] {
	case "summary":
		fmt.Println("[INFO] Menjalankan command: summary")
		return 0
	case "activity":
		fmt.Println("[INFO] Menjalankan command: activity")
		return 0
	case "report":
		fmt.Println("[INFO] Menjalankan command: report")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "[ERROR] Command tidak dikenal: %s\n", args[0])
		fmt.Fprintln(os.Stderr, "Gunakan 'gitveyra help' untuk melihat daftar command.")
		return 1
	}
}

func printHelp() {
	fmt.Println(`GitVeyra - Read-only Git Repository Activity Summarizer

Penggunaan:
  gitveyra <command> [flags]

Command:
  summary   Tampilkan ringkasan singkat repository
  activity  Tampilkan aktivitas commit, author, dan file
  report    Buat laporan aktivitas dalam format Markdown
  help      Tampilkan bantuan ini`)
}