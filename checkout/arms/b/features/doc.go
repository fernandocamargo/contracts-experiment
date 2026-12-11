// Package features holds one folder per feature: feature.json (what the feature is) and contracts.go (its
// decisions). The build writes each folder's zz_generated.go and the service.
package features

//go:generate go run ../cmd/generate ../features ../service
