.PHONY: up sim down test watch db-stats

up:
	docker compose up --build -d

watch:
	docker compose -f docker-compose.yml -f docker-compose.dev.yml up --build --watch

sim:
	docker compose -f docker-compose.simulator.yml up --build -d

down:
	docker compose -f docker-compose.simulator.yml down
	docker compose down

test:
	cd backend && go vet ./... && go test -race ./...
	cd simulator && go vet ./... && go test -race ./...
	cd frontend && npm run lint && npx tsc -b

db-stats:
	docker compose exec -T timescaledb sh -c 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"' < scripts/db_stats.sql
