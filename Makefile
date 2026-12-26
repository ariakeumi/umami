.PHONY: build assets test
build: assets
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o umami-lite .

assets:
	cd web && pnpm install --ignore-scripts --frozen-lockfile && node build.mjs

test: assets
	node --test web/*.test.mjs
	go test -count=1 ./...
	go vet ./...
