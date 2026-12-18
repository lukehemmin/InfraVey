# 설치 및 운영

## 로컬 Compose 설치

Docker Compose v2, OpenSSL 및 Bash가 필요하다. 새 설치에서는 다음을 실행한다.

```sh
./deployments/init.sh
./deployments/check-secrets.sh && docker compose up -d --build
```

운영체제/브라우저의 공식 절차로 `deployments/secrets/tls-ca.crt`를 신뢰하도록 설정한 다음 `https://localhost:8443`에 접속한다. 설치 토큰은 호스트의 `deployments/secrets/setup-token` 파일에 있다. 본인 계정과 12–128바이트 비밀번호를 지정한 뒤 로그인한다. CA **개인키** 및 설치 토큰을 다른 호스트나 저장소에 복사하지 않는다.

별도 Linux 서버를 등록하려면 **초기화 전에** `.env.example`를 `.env`로 복사해 접근 가능한 사설 IP로 `INFRAVEY_BIND_HOST`를 지정하고, 브라우저가 쓰는 주소를 `INFRAVEY_PUBLIC_ORIGIN`에 정확히 설정한다(경로 없음, 기본 HTTPS 포트 `443`은 생략). `./deployments/init.sh --tls-names "infravey.example.net"`으로 해당 이름을 TLS 인증서에 포함한다. 예시 도메인은 실제 내부 이름으로 교체한다. 방화벽으로 HTTPS와 gRPC의 출발지를 제한한다. 기본 바인딩은 루프백이고, DB 및 Core REST는 게시되지 않는다.

## Linux Agent 연결

개발 머신에서 `go build -o infravey-agent ./agent`로 바이너리를 만든다. 다른 아키텍처는 예를 들어 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o infravey-agent ./agent`로 빌드한다. 등록 화면에서 발급한 토큰을 대상 서버에서 **Agent를 실행할 일반 계정 소유**의 `0600` 파일에 임시 보관한다. `tls-ca.crt`만 복사하고, 본인 서버에서 생성한 파일임을 확인한다.

```sh
./infravey-agent enroll --server https://infravey.example.net:8443 \
  --ca ./tls-ca.crt --token-file ./agent-enrollment-token \
  --state-dir "$HOME/.local/state/infravey-agent"
./infravey-agent run --address infravey.example.net:9443 \
  --ca ./tls-ca.crt --state-dir "$HOME/.local/state/infravey-agent"
```

발급 토큰 파일은 등록 이후 보관할 필요가 없다. `run`은 포그라운드 프로세스이며 서버에서 열어야 할 Agent 포트는 없다. systemd 서비스 설치 자동화는 아직 제공하지 않는다.

## 유지보수

`docker compose ps`와 `docker compose logs core web proxy`로 상태를 확인한다. `docker compose down`은 볼륨을 유지한다. `down -v`는 DB를 삭제하므로 일반 종료나 업그레이드 절차에 사용하지 않는다. 업그레이드 전 PostgreSQL 논리 백업과 Agent CA·TLS 비밀 자료를 별도 보호된 저장소에 백업하고, 빈 환경에서 복구를 검증한다. DB 초기화 비밀번호 파일을 바꾸는 것만으로 기존 DB의 비밀번호가 회전되지는 않는다. 무중단 키 회전·자동 백업·복구는 아직 없다.
