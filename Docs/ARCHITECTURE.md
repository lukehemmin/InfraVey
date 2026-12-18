# 아키텍처

- `apps/web`: Next.js App Router. 브라우저는 같은 HTTPS Origin으로만 REST 요청을 보낸다. Web은 내부 Core에 전달하고 실데이터 및 상태를 표시한다.
- `core/`: Go/Chi REST, PostgreSQL과 Protobuf/gRPC 수집 서버. 브라우저용 HTTP 포트는 내부 네트워크에만 연결한다. gRPC는 별도 TLS 포트에서 Core가 직접 인증한다.
- `agent/`: Linux Go 프로그램. 설치 서버에서 외부로만 연결하고 CPU, RAM, `/` 디스크, 인터페이스 누적 트래픽을 수집한다. 리모트 명령·Docker 소켓·root 권한이 필요하지 않다.
- `deployments/`: Caddy HTTPS 진입점, 생성된 설치 시크릿 및 TLS 자료, Compose 정의. 저장소는 PostgreSQL만 필수다.

웹 요청: 브라우저 → Caddy → Web → REST Core → PostgreSQL. 등록 요청은 같은 HTTPS 경로이고, 등록 이후 수집은 Agent → mTLS Core → PostgreSQL이다. Provider는 후속 단계에서 capability 단위로 추가하며 지원하지 않는 기능은 노출하지 않는다.
