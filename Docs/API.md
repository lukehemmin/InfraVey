# REST API

모든 아래 경로에는 `/api/v1` 접두사가 붙는다. JSON 및 `204 No Content` 응답을 사용한다. 오류 응답은 `{"error":{"code":"…","message":"…"}}`이며 `X-Request-Id`를 반환한다. 브라우저에서 상태를 변경하는 요청은 설정과 일치하는 `Origin` 및 필요한 세션이 있어야 한다.

| 메서드/경로 | 입력 및 동작 |
|---|---|
| `GET /setup` | `{initialized}` |
| `POST /setup` | `{email,password,setup_token}` → `204`, 최초 1회 |
| `POST /auth/login` | `{email,password}` → `204`와 보안 세션 쿠키 |
| `POST /auth/logout` | 세션 만료·쿠키 삭제 → `204` |
| `GET /auth/me` | 현재 사용자·조직·역할 |
| `GET /nodes` | `{items,next_cursor}`, 선택적 `limit`, `cursor` (잘못된 cursor는 `400`) |
| `GET /nodes/{id}` | 조직 범위 내 서버 식별 정보, 온라인 여부, `agent` (아래) |
| `GET /nodes/{id}/metrics` | `{items,resolution,step_seconds}`. `minutes` 기본 15, 최대 43200(30일). 시간 오름차순, 미수집 항목 `null` (아래) |
| `POST /agents/enrollment-tokens` | `{name}` → `201 {token,expires_at}` (관리자) |
| `POST /agents/enroll` | `{token,csr_pem}` → `{agent_id,certificate_pem,ca_pem}`; 브라우저 세션 대신 일회용 토큰 사용 |
| `POST /agents/{id}/revoke` | 조직 내 Agent 또는 노드 ID로 폐기 → `204` (관리자) |
| `GET /members` | `{items:[{id,email,role,disabled,self,manageable}],assignable_roles}` (관리자, 최대 500) |
| `POST /members/{id}/role` | `{role}` → `204`. 자신보다 낮은 역할의 구성원에게 낮은 역할만 부여 (관리자) |
| `POST /members/{id}/disable`, `/enable` | 비활성화 시 세션 즉시 삭제 → `204` (관리자) |
| `GET /invitations` | 대기 중인 초대 `{items}` (관리자) |
| `POST /invitations` | `{email,role}` → `201 {id,email,role,token,expires_at}`. 토큰은 한 번만 반환, 해시만 저장, 기본 72시간(`INFRAVEY_INVITE_TTL`). 같은 이메일의 대기 초대를 대체 (관리자) |
| `POST /invitations/{id}/revoke` | `204` (관리자) |
| `POST /invitations/inspect` | `{token}` → `{email,role,expires_at}`; 세션 불필요, 무효면 `404 invalid_invitation` |
| `POST /invitations/accept` | `{token,password}` → `204`, 계정 생성. 약한 비밀번호는 초대를 소비하지 않음 |
| `GET /audit-logs` | 조직 범위 `{items}`, 선택적 `limit` (관리자) |

**메트릭 해상도:** `minutes` ≤ 60이면 원본 샘플(`resolution:"raw"`, `step_seconds:0`, 최근 최대 2,000점), ≤ 1440이면 1분 버킷(`"1m"`, 60), 그보다 길면 1시간 버킷(`"1h"`, 3600)을 반환한다. 버킷 항목의 `recorded_at`은 버킷 시작 시각이다. CPU·메모리 사용량·디스크 사용량은 버킷 안 측정값의 평균이고, 총량은 최댓값이다. 측정값이 없는 버킷 항목은 `null`이며, 샘플이 없는 버킷은 항목 자체가 없어 그래프에 빈 구간으로 나타난다. `network_rx_bytes_per_second`/`network_tx_bytes_per_second`는 Agent가 측정한 바이트 변화량 합 ÷ 그 변화량이 덮는 시간이다(측정 안 됨이면 `null`). 누적 카운터 `network_rx_bytes`/`network_tx_bytes`는 원본 샘플에만 있고 버킷에서는 `null`이다. 1분 버킷은 약 30초마다 갱신되며, 진행 중인 마지막 1분·1시간 버킷은 부분 집계다.

노드 항목의 `agent`는 Agent가 없으면 `null`이고, 있으면 `{"revoked": bool, "certificate_expires_at": string|null}`이다. `certificate_expires_at`은 현재 유효한 인증서 중 가장 늦은 만료 시각이며, 폐기되었거나 유효한 인증서가 없으면 `null`이다. 잘못된 형식의 노드 ID는 DB 조회 없이 `404`를 반환한다.

Core 내부 `GET /healthz`는 DB 연결 상태를 확인한다. OpenAPI 자동 생성 및 고급 쿼리 기능은 후속 작업이다.
