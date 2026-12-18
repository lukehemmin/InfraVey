# InfraVey

*Your infrastructure. Your rules.*

InfraVey는 자체 호스팅 인프라 관리 플랫폼입니다. 현재 Phase 1 미리보기는 Linux 서버의 실제 CPU·메모리·루트 파일시스템·네트워크 메트릭을 수집해 영어/한국어 대시보드에 표시합니다. 클라우드 계정이나 텔레메트리 전송은 필요하지 않습니다.

```sh
./deployments/init.sh
./deployments/check-secrets.sh && docker compose up -d --build
```

기본 URL은 `https://localhost:8443`입니다. 최초 접속 전에 배포용 CA를 신뢰하도록 설정하고, 생성된 설치 토큰으로 관리자 계정을 만드세요. 자세한 절차 및 별도 Linux 서버 등록 방법은 [설치 안내](Docs/DEPLOYMENT.md)에 있습니다.

- [문서 인덱스](Docs/README.md) · [현재 진척 및 미검증 항목](Docs/PROGRESS.md)
- [아키텍처](Docs/ARCHITECTURE.md) · [테스트](Docs/TESTING.md)
- 공개 인터넷 운영용 출시는 아직 아닙니다. [보안 제한](Docs/SECURITY.md)과 [라이선스 상태](Docs/LICENSING.md)를 확인하세요.