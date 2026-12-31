.PHONY: test vet build check

test:
	GOWORK=off go -C backend test -short -count=1 ./...
	GOWORK=off go -C extensions/study-journal/backend test -count=1 ./...

vet:
	GOWORK=off go -C backend vet ./...
	GOWORK=off go -C extensions/study-journal/backend vet ./...

build:
	GOWORK=off go -C backend build ./cmd/server ./cmd/migrate

check: vet test build
	if [ -f web/package.json ] && [ -d web/node_modules ]; then \
		npm --prefix web run typecheck && \
		npm --prefix web run test:standalone && \
		npm --prefix web run build; \
	fi
