.PHONY: tidy test cobertura rodar-memoria subir descer logs

tidy:            ## baixa dependências e gera o go.sum
	go mod tidy

test:            ## roda todos os testes com detector de condição de corrida
	go test -race ./...

cobertura:       ## gera relatório de cobertura em HTML
	go test -coverprofile=cobertura.out ./...
	go tool cover -html=cobertura.out

rodar-memoria:   ## sobe só a API, sem banco nem Redis
	go run ./cmd/agenda

subir:           ## sobe MySQL, Redis e os dois serviços
	docker compose up --build -d

descer:
	docker compose down

logs:
	docker compose logs -f agenda notificacoes
