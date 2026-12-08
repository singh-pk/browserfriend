// Not a Go module of its own: this file keeps site/ out of the browserfriend module, so `go install`
// downloads and `go test ./...` never include the website (Go skips any folder with its own go.mod).
module github.com/singh-pk/browserfriend/site

go 1.27
