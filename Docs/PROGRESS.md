# 개발 진척

**현재 단계:** Phase 1 — Foundation & MVP 진행 중 (2026-12-18 기준)

## 완료 및 확인된 기능

- 모노레포: Go Core·Linux Agent·Protobuf, Next.js Web, Compose/Caddy 배포와 `Docs/`.
- Core: 번호 순 PostgreSQL 마이그레이션, 설치 토큰 기반 최초 소유자 생성, Argon2id 로그인 및 HttpOnly 세션, 고정 RBAC, 조직 범위 서버·메트릭 조회, 일회용 등록 토큰, CSR 기반 독립 Agent 인증서, mTLS 수집 및 폐기, 기본 감사 로그, 24시간 원본 보존.
- **Agent 인증서 자동 갱신 (2026-12-18):** `Renew` RPC, 인증서별 상태 테이블(마이그레이션 002), 새 인증서 첫 사용 시 이전 인증서 대체, 새 키 요구, 재요청 간격 제한, `INFRAVEY_AGENT_CERT_TTL` 설정.
- Agent: 아웃바운드 HTTPS 등록 및 gRPC mTLS, 5초 메트릭·10초 Heartbeat, 지터 백오프 재연결, 수명 1/3 남았을 때 자동 갱신 후 재연결. 수집 실패 항목은 0이 아닌 `null`이다. 환경 변수(`INFRAVEY_AGENT_*`)로 기본값 설정 가능.
- **systemd 설치 (2026-12-18):** `deployments/agent/install.sh`(전용 시스템 계정 생성·등록·서비스 시작·재설치·제거)와 하드닝된 `infravey-agent.service`.
- Web: 실제 API를 사용하는 설치·로그인·개요·서버 목록·상세 그래프·등록·설정 화면, 영어/한국어, Light/Dark/System 테마. 노드 상세에 Agent 인증서 만료일과 폐기·만료 임박(30일)·무효 경고 표시.
- **자동 새로고침 (2026-12-18, Codex 리뷰 반영):** 서버 목록·노드 상세가 보이는 동안 10초마다 갱신한다(결정 D09). 이전에는 수동 새로고침 전까지 오프라인 전환과 새 샘플이 화면에 나타나지 않았다.
- **갱신 경쟁 조건 수정 (2026-12-18, Codex 리뷰 반영):** 등록 직후 갱신이 먼저 끝나고 등록 인증서의 첫 보고가 나중에 처리되면, 새 갱신본까지 대체되어 Agent가 재등록 전까지 차단되던 문제를 고쳤다. 첫 사용은 자기보다 먼저 발급된 인증서만 대체한다.

## 실제 테스트 결과

- `go test -race`를 PostgreSQL 16 임시 DB로 실행해 통과:
  - 설치 토큰·Origin 보호, 최초 설정 1회, 로그인, viewer 권한 거부, 등록 토큰 재사용·만료 거부, 메트릭 저장, 조직 격리, 마이그레이션 재실행, 폐기된 Agent mTLS 거부
  - 갱신: 등록 직후 재요청 거부(`ResourceExhausted`), 기존 키 재사용 거부, 새 인증서 사용 전에는 이전 인증서 유지, 사용 후 이전 인증서 거부, 폐기 후 갱신 거부, 잘못된 UUID 400/404
  - 업그레이드: v1 DB(등록된 Agent 포함) → v2 이전 후 기존 인증서가 계속 유효
  - 경쟁 조건 회귀: 등록 → 첫 보고 전 갱신 → 등록 인증서 첫 보고 → 갱신본 보고 성공 → 등록 인증서 거부. 수정 전 코드에서는 갱신본이 `bad certificate`로 거부되는 것을 재현했다.
- Agent 단위 테스트: 갱신 시점 계산, 실패 후 재시도, 잘못된 인증서(다른 CA·만료일 미연장·RPC 오류)는 저장하지 않음, 갱신 후 새 인증서로 재연결해 보고. 3회 반복 실행해 통과.
- **실제 갱신 E2E:** Core(인증서 수명 3분) + Agent를 `systemd-run --user`로 운영 유닛의 하드닝 옵션(23개)을 적용해 실행. 자동 갱신 → 이전 인증서 대체 → 새 인증서로 보고 지속, 감사 로그 `agent.certificate.renew` 기록, API의 만료일 갱신을 확인했다. 단, 사용자 매니저 특성상 `User=`, `StateDirectory=`, `PrivateTmp=`, `ProtectHome=`는 적용하지 못했다.
- 실제 Linux 프로세스 스모크(Phase 1): 실제 메트릭 저장, Agent 정지 후 30초 뒤 오프라인, 재시작 후 같은 서버 온라인, Core 재시작 후 데이터·세션 보존.
- **자동 새로고침 브라우저 E2E:** 실제 Core·standalone Web·Agent에 headless Chrome 두 탭(노드 상세, 서버 목록)을 열고 아무 조작도 하지 않은 채 관찰했다. 보이는 탭은 25초 동안 2회 갱신(마지막 수신 시각 증가), 숨겨진 탭은 요청 0회, 다시 보이자 1.5초 안에 갱신. Agent 정지 30초 뒤 두 화면 모두 오프라인으로 전환. Core 정지 후에는 마지막 데이터를 유지한 채 경고 표시. 콘솔 오류 0건.
- Web: lint, typecheck, build, `npm test`(9개: 형식 6개, 폴링 스케줄러 3개), `npm run test:standalone` 통과. 실제 Core·Agent에 연결한 headless Chrome으로 노드 상세의 인증서 상태(유효·만료 임박·폐기)를 영어/한국어, 다크 모드, 390px 폭에서 확인했고 콘솔 오류는 없었다.
- `shellcheck`(배포 스크립트 전체), `systemd-analyze verify`(바이너리 경로 외 경고 없음), `go vet`, Linux ARM64 빌드 통과.
- GitHub Actions CI(PR #1): Go+PostgreSQL 17 통합 테스트, Web, Docker 이미지 빌드·Compose·Caddyfile 검증 통과.

## 미검증 및 미완료

- 로컬 Docker 권한이 없어 `docker compose up` 전체 기동은 CI의 빌드·설정 검증까지만 확인했다. 별도 Linux VM/물리 서버 E2E와 root 권한이 필요한 `install.sh` 실제 실행은 아직 하지 않았다.
- 2FA, 초대·비활성화·세션 관리 UI, 커스텀 역할, Agent CA·서버 TLS 인증서 교체 절차, 메트릭 장기 집계와 Agent 오버헤드 벤치마크, Playwright E2E는 아직 없다.
- 네트워크 값은 누적 바이트 카운터로 표시된다. 재부팅·카운터 초기화를 반영한 전송률 계산은 아직 없다.
- 보안 검토 전에는 공개 인터넷에 노출하지 않는다. 라이선스는 미확정이다.

## 다음 작업

1. 권한 있는 테스트 환경(VM)에서 Compose 전체 기동과 `install.sh`로 별도 Linux 서버 등록을 실행해 MVP 23개 시나리오를 재검증한다.
2. 네트워크 전송률 계산(카운터 초기화 처리)과 메트릭 1분/1시간 집계·보존 작업.
3. Playwright 회귀 테스트, MFA·세션 관리, Agent 리소스 사용량 벤치마크.
