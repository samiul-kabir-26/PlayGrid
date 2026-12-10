.PHONY: help build run test vet fmt docker-build up down logs demo-bundle check-bundle clean

help:
	@echo "Game Platform"
	@echo "  make build        Build the API binary into bin/game-platform"
	@echo "  make run          Run the API locally (expects DATABASE_URL etc.)"
	@echo "  make test         Run unit tests"
	@echo "  make vet          Run go vet"
	@echo "  make docker-build Build the container image"
	@echo "  make up           Start Postgres + API with docker compose"
	@echo "  make down         Stop docker compose services"
	@echo "  make logs         Follow API logs"
	@echo "  make demo-bundle  Package ../Thief Puzzle/dist as a demo ZIP"
	@echo "  make check-bundle ZIP=file.zip  Validate a bundle with platform rules"

build:
	go build -trimpath -o bin/game-platform ./cmd/api

run:
	go run ./cmd/api

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

docker-build:
	docker build -f deployments/Dockerfile -t game-platform:local .

up:
	docker compose -f deployments/docker-compose.yml up --build -d

down:
	docker compose -f deployments/docker-compose.yml down

logs:
	docker compose -f deployments/docker-compose.yml logs -f api

demo-bundle:
	./scripts/package-game.sh "../Thief Puzzle/dist" thief-puzzle "Thief Puzzle" 1.0.0 landscape demo/thief-puzzle-1.0.0.zip

check-bundle:
	go run ./cmd/bundlecheck $(ZIP)

clean:
	rm -rf bin data demo
