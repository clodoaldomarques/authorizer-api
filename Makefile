.PHONY: run test cover arch-check fmt vet docker-up docker-down docker-logs up down restart logs apply destroy reload terraform

run:
	export $$(cat .env | xargs) && go run cmd/main.go

test:
	go test ./...

cover:
	go test ./... -coverprofile cover.out
	go tool cover -html=cover.out

fmt:
	gofmt -w .

vet:
	go vet ./...

arch-check:
	./scripts/check-architecture.sh

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down -v

docker-logs:
	docker compose logs -f $(service)

up: docker-up

down: docker-down

restart: down up

logs:
	docker compose logs $(container)

# Aplica somente os manifests; recursos AWS do lab são provisionados pelo infra-local.
apply:
	kubectl apply -f scripts/k8s/

destroy:
	kubectl delete -f scripts/k8s/ --ignore-not-found

reload: destroy apply

terraform:
	@if [ ! -d "scripts/terraform/.terraform" ]; then terraform -chdir=scripts/terraform/ init; fi
	terraform -chdir=scripts/terraform/ plan
	terraform -chdir=scripts/terraform/ apply -auto-approve

