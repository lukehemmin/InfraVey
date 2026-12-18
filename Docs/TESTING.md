# 검증 안내

- 단위 테스트: `go test -race ./...`, `cd apps/web && npm test`.
- PostgreSQL 통합 테스트: 테스트 전용 **새 DB**를 만든 뒤 `INFRAVEY_TEST_DATABASE_URL`을 설정하여 `go test -race ./...`를 실행한다. 지정한 DB는 삭제하지 않지만 운영 DB에 사용하면 안 된다. 마이그레이션 업그레이드 테스트는 같은 서버에 임시 DB(`infravey_migration_*`)를 만들었다가 지우므로 `CREATEDB` 권한이 필요하고, 권한이 없으면 건너뛴다. 환경 변수를 비우면 통합 테스트는 모두 건너뛴다.
- 셸 스크립트: `shellcheck -x deployments/*.sh deployments/agent/install.sh scripts/*.sh`.
- **브라우저 E2E** (`apps/web/e2e/`, Playwright): `scripts/e2e.sh`가 실제 스택을 띄운다. 구성은 Core, standalone Web, TLS 프런트(운영의 Caddy 역할), 테스트가 직접 등록·시작·중지하는 실제 Agent다. 각 실행은 임시 DB(`infravey_e2e_*`)와 임시 비밀값을 만들고 끝나면 지운다. 브라우저는 설치된 Google Chrome(`channel: chrome`)을 쓴다. 테스트 브라우저만 임시 CA 검증을 건너뛰고, Agent 등록·접속은 실제 인증서 체인을 검증한다. 시나리오는 다음과 같다.
  - 첫 방문 시 설정 화면, 잘못된 설정 토큰 거부, 최초 소유자 1회 생성, 잘못된 비밀번호 거부와 로그인
  - 빈 목록, 설정 화면에서 등록 토큰 발급, CLI 등록, 새로고침 없이 온라인 전환
  - 상세 화면의 실측 CPU·전송률, 6시간 구간의 1분 평균 표시
  - 한국어·다크 테마 전환과 새로고침 후 유지, 390px 폭 가로 넘침 없음
  - Agent 중지 후 새로고침 없이 오프라인 전환, 폐기 후 Agent 재접속 실패
  - 로그아웃 후 보호된 경로 접근 차단, 아이콘 제공
  - 의도한 403·401 외 실패 요청과 콘솔 오류 없음
- 실행: `INFRAVEY_E2E_DATABASE_URL`에 `CREATE DATABASE` 권한이 있는 **일회용** PostgreSQL을 지정하고, `cd apps/web && npm run build` 후 `scripts/e2e.sh`를 실행한다. 실패하면 `apps/web/test-results/`에 스크린샷과 trace가 남고, Core·Web 로그 끝부분을 출력한다. CI의 `e2e` 작업이 PR마다 같은 스크립트를 실행한다.
- **Agent 리소스 벤치마크:** `INFRAVEY_E2E_DATABASE_URL`에 일회용 PostgreSQL을 지정하고 `scripts/bench-agent.sh [초]`(기본 300초)를 실행한다. E2E와 같이 임시 DB와 비밀값을 만들고 끝나면 지운다. Core·TLS 프런트·실제 Agent를 띄워 등록하고, 15초 예열 뒤 Agent의 CPU 시간(`/proc/<pid>/stat`), 1초 간격 `VmRSS` 최댓값, 스레드 수, Core 연결의 송수신 바이트(`ss -ti`의 `bytes_sent`/`bytes_received`, TLS 레코드 포함·IP/TCP 헤더 제외), 저장된 샘플 수, 바이너리 크기, Core CPU를 출력한다. 측정값을 읽지 못하면(`ss` 없음·실패, Core 연결이 정확히 1개가 아님, 측정 중 재연결, `/proc` 항목 없음) 0을 출력하지 않고 오류로 종료한다. 값은 호스트에 따라 다르므로 같은 장비에서 전후를 비교하는 용도이며 CI에서는 실행하지 않는다. 포트는 `BENCH_CORE_HTTP_PORT`·`BENCH_CORE_GRPC_PORT`·`BENCH_FRONT_PORT`로 바꿀 수 있다.
- 인증서 갱신 수동 확인: Core에 `INFRAVEY_AGENT_CERT_TTL=3m`을 주고 Agent를 실행하면 약 2분 안에 로그에 `certificate renewed`가 나오고, 감사 로그에 `agent.certificate.renew`가 기록된다.
- 웹 프록시 테스트는 `npm run build` 이후 `npm run test:standalone`으로 실행한다. 프록시 테스트의 업스트림은 모의 Core이며 전체 배포 테스트는 아니다.
- 실제 확인: 사설 테스트 환경에서 설치 후 별도 Linux 호스트를 등록한다. 서버 상세에 메트릭이 표시되는지, Agent 중지 30초 후 오프라인인지, `run` 재시작 후 같은 서버가 온라인인지, Core 재시작 후 이력이 보존되는지 확인한다.

이 세션의 결과와 제한은 [PROGRESS.md](PROGRESS.md)를 참조한다.
