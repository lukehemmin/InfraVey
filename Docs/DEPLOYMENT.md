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

개발 머신에서 `go build -o infravey-agent ./agent`로 바이너리를 만든다. 다른 아키텍처는 예를 들어 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o infravey-agent ./agent`로 빌드한다. 대상 서버에는 바이너리, `deployments/agent/` 디렉터리, `tls-ca.crt`(**인증서만**, 개인키 제외)를 복사한다. 웹의 등록 화면에서 발급한 토큰은 `0600` 파일에 임시 보관한다. 토큰은 15분 뒤 만료된다.

### systemd 서비스로 설치 (권장)

대상 서버에서 root로 실행한다. 실행 전에 스크립트 내용을 확인한다.

```sh
sudo ./deployments/agent/install.sh \
  --binary ./infravey-agent \
  --server https://infravey.example.net:8443 \
  --address infravey.example.net:9443 \
  --ca ./tls-ca.crt \
  --token-file ./agent-enrollment-token
```

스크립트가 하는 일:
- 로그인할 수 없는 시스템 계정 `infravey-agent`를 만든다. Agent는 root로 실행되지 않는다.
- 바이너리를 `/usr/local/bin/infravey-agent`, 설정을 `/etc/infravey-agent/agent.env`(root 소유, 0640), CA를 `/etc/infravey-agent/server-ca.crt`에 설치한다.
- `/var/lib/infravey-agent`(0700, Agent 계정 소유)에 등록하고 [`infravey-agent.service`](../deployments/agent/infravey-agent.service)를 활성화·시작한다.
- 유닛은 권한 상승 차단, 읽기 전용 파일시스템(상태 디렉터리만 쓰기 가능), 시스템 콜·주소 체계 제한, 메모리 128MiB 상한 등 하드닝 옵션을 적용한다.

이미 등록된 서버에서 다시 실행하면 바이너리·유닛·설정만 갱신하고 identity는 그대로 둔다(`--token-file` 불필요). 상태 확인은 `systemctl status infravey-agent`, 로그는 `journalctl -u infravey-agent -f`로 한다. 제거는 `--uninstall`, identity와 계정까지 지우려면 `--uninstall --purge`를 쓴다. purge 전에 웹에서 해당 노드를 폐기한다.

공개 CA가 서명한 서버 인증서를 쓰면 `--ca`를 생략한다. 이때는 시스템 신뢰 저장소를 사용한다.

### 수동 실행 (테스트용)

```sh
./infravey-agent enroll --server https://infravey.example.net:8443 \
  --ca ./tls-ca.crt --token-file ./agent-enrollment-token \
  --state-dir "$HOME/.local/state/infravey-agent"
./infravey-agent run --address infravey.example.net:9443 \
  --ca ./tls-ca.crt --state-dir "$HOME/.local/state/infravey-agent"
```

상태 디렉터리는 실행 계정 소유의 0700이어야 한다. `run`은 포그라운드 프로세스이며 서버에서 열어야 할 Agent 포트는 없다.

### 인증서 갱신

Agent 인증서(기본 365일)는 수명의 1/3이 남으면 자동으로 갱신된다. 별도 작업은 필요 없다. 노드 상세 화면에 인증서 만료일이 표시되고, 30일 이내로 남으면 갱신이 실패하고 있다는 경고가 나온다. 이때 Agent 로그에서 `certificate renewal failed`를 확인한다. 이미 만료되었거나 폐기된 인증서는 갱신할 수 없으므로 노드를 폐기하고 재등록한다.

## 유지보수

`docker compose ps`와 `docker compose logs core web proxy`로 상태를 확인한다. `docker compose down`은 볼륨을 유지한다. `down -v`는 DB를 삭제하므로 일반 종료나 업그레이드 절차에 사용하지 않는다. 업그레이드 전 PostgreSQL 논리 백업과 Agent CA·TLS 비밀 자료를 별도 보호된 저장소에 백업하고, 빈 환경에서 복구를 검증한다. DB 초기화 비밀번호 파일을 바꾸는 것만으로 기존 DB의 비밀번호가 회전되지는 않는다. 무중단 키 회전·자동 백업·복구는 아직 없다.
