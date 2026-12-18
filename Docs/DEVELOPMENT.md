# 개발

Go와 Node.js 22, npm, Bash 및 PostgreSQL이 필요하다. Go 버전과 정확한 의존성은 `go.mod` 및 `apps/web/package-lock.json`이 기준이다.

```sh
go build ./...
go vet ./...
go test -race ./...
cd apps/web
npm ci
npm run lint
npm run typecheck
npm test
npm run build
npm run test:standalone
# 일회용 PostgreSQL이 있을 때: 브라우저 E2E (TESTING.md 참고)
INFRAVEY_E2E_DATABASE_URL=postgres://… ../../scripts/e2e.sh
# Agent 리소스 측정(같은 일회용 PostgreSQL, 기본 300초)
INFRAVEY_E2E_DATABASE_URL=postgres://… ../../scripts/bench-agent.sh 300
```

Go 프로토콜 파일은 저장소에 포함되어 빌드에 `protoc`이 필요하지 않다. 스키마를 변경할 때는 `protoc`과 `protoc-gen-go@v1.36.12`, `protoc-gen-go-grpc@v1.6.2`를 설치한 뒤 루트에서 실행한다.

```sh
protoc --go_out=. --go_opt=paths=source_relative \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative proto/agentv1/agent.proto
```

로컬 통합 실행은 [설치 문서](DEPLOYMENT.md)를 참고한다. Next 서버의 `CORE_INTERNAL_URL`은 Compose 밖에서 실행할 때의 내부 API URL이며, HTTPS 진입점 및 `INFRAVEY_PUBLIC_ORIGIN`을 별도로 제공해야 한다.
