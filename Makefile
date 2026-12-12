.PHONY: up down restart migrate test lint build scan-logs

up: build
	docker-compose up -d

down:
	docker-compose down

restart:
	docker-compose restart

migrate:
	docker-compose run --rm migrate

test:
	@echo "--- Running Unit Tests (api: go test ./...) ---"
	cd api && go test ./...

lint:
	@echo "--- Running Static Linting Analysis (api: golangci-lint) ---"
	cd api && golangci-lint run

build: test lint

# Tail the API logs; the library scanner logs every index here.
scan-logs:
	docker logs -f openphoto_api