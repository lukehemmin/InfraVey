# 개발 진척

**현재 단계:** Phase 1 — Foundation & MVP 진행 중 (2026-12-18)

## 완료 및 확인된 기능

- 모노레포: Go Core·Linux Agent·Protobuf, Next.js Web, Compose/Caddy 배포와 `Docs/`.
- Core: PostgreSQL 마이그레이션, 설치 토큰 기반 최초 소유자 생성, Argon2id 로그인 및 HttpOnly 세션, 고정 RBAC, 조직 범위 서버·메트릭 조회, 일회용 등록 토큰, CSR 기반 독립 Agent 인증서, mTLS 수집 및 폐기, 기본 감사 로그, 24시간 원본 보존.
- Agent: 아웃바운드 HTTPS 등록 및 gRPC mTLS, 5초 메트릭·10초 Heartbeat, 지터 백오프 재연결. 수집 실패 항목은 0이 아닌 `null`이다.
- Web: 실제 API를 사용하는 설치·로그인·개요·서버 목록·상세 그래프·등록·설정 화면, 영어/한국어, Light/Dark/System 테마.

## 실제 테스트 결과

- `go test -race`를 PostgreSQL 16 임시 DB로 실행: 설치 토큰·Origin 보호, 최초 설정 1회, 로그인, viewer 권한 거부, 등록 토큰 재사용·만료 거부, 메트릭 저장, 조직 격리, 마이그레이션 재실행, 폐기된 Agent mTLS 거부가 통과했다.
- 실제 Linux 프로세스 스모크: 임시 PostgreSQL + Core 바이너리 + Next standalone + 로컬 HTTPS 프록시 + Agent 바이너리를 사용했다. 생성된 TLS CA로 등록했고 실제 Linux 메트릭 2건 저장, Agent 정지 후 30초 뒤 오프라인, 재시작 후 같은 서버 온라인, Core 재시작 후 데이터·세션 보존을 확인했다.
- Web: `npm run lint`, `npm run typecheck`, `npm run build`, `npm test`(4개), `npm run test:standalone`(모의 Core 대상 프록시·리다이렉트·64 KiB 본문 제한)이 통과했다. 실제 Core·Agent에 연결한 headless Chrome에서 로그인, 4개 그래프, 다크 모드, 한국어, 390px 폭을 확인했다.
- `go vet ./...`, `go build -mod=readonly ./...`, Linux ARM64 Agent 크로스 빌드가 통과했다. 배포 초기화 스크립트의 인증서 생성·재실행 보존은 실제로 실행했다.

## 미검증 및 미완료

- Docker 소켓 권한이 없어 `docker compose up`, 이미지 빌드, Caddy 컨테이너 실행 및 별도 Linux VM/물리 서버 E2E는 확인하지 못했다. 위 스모크는 동일 호스트 프로세스 테스트다.
- 2FA, 초대·비활성화·세션 관리 UI, 커스텀 역할, 인증서 자동 갱신, systemd 설치 자동화, 메트릭 장기 집계와 Agent 오버헤드 벤치마크, Playwright E2E는 아직 없다.
- 네트워크 값은 누적 바이트 카운터로 표시된다. 재부팅·카운터 초기화를 반영한 전송률 계산은 아직 없다.
- 보안 검토 전에는 공개 인터넷에 노출하지 않는다. 라이선스는 미확정이다.

## 다음 작업

1. 권한 있는 테스트 환경에서 Compose와 별도 Linux VM으로 MVP 23개 시나리오를 재검증한다.
2. 인증서 갱신 및 systemd 전용 계정 설치를 구현한다.
3. Playwright 회귀 테스트, MFA·세션 관리, 장기 메트릭 집계와 리소스 벤치마크를 추가한다.
