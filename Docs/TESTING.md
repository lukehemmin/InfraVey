# 검증 안내

- 단위 테스트: `go test -race ./...`, `cd apps/web && npm test`.
- PostgreSQL 통합 테스트: 테스트 전용 **새 DB**를 만든 뒤 `INFRAVEY_TEST_DATABASE_URL`을 설정하여 `go test -race ./...`를 실행한다. 지정한 DB는 삭제하지 않지만 운영 DB에 사용하면 안 된다. 마이그레이션 업그레이드 테스트는 같은 서버에 임시 DB(`infravey_migration_*`)를 만들었다가 지우므로 `CREATEDB` 권한이 필요하고, 권한이 없으면 건너뛴다. 환경 변수를 비우면 통합 테스트는 모두 건너뛴다.
- 셸 스크립트: `shellcheck -x deployments/*.sh deployments/agent/install.sh`.
- 인증서 갱신 수동 확인: Core에 `INFRAVEY_AGENT_CERT_TTL=3m`을 주고 Agent를 실행하면 약 2분 안에 로그에 `certificate renewed`가 나오고, 감사 로그에 `agent.certificate.renew`가 기록된다.
- 웹 프록시 테스트는 `npm run build` 이후 `npm run test:standalone`으로 실행한다. 프록시 테스트의 업스트림은 모의 Core이며 전체 배포 테스트는 아니다.
- 실제 확인: 사설 테스트 환경에서 설치 후 별도 Linux 호스트를 등록한다. 서버 상세에 메트릭이 표시되는지, Agent 중지 30초 후 오프라인인지, `run` 재시작 후 같은 서버가 온라인인지, Core 재시작 후 이력이 보존되는지 확인한다.

이 세션의 결과와 제한은 [PROGRESS.md](PROGRESS.md)를 참조한다.
