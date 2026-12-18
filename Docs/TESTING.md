# 검증 안내

- 단위 테스트: `go test -race ./...`, `cd apps/web && npm test`.
- PostgreSQL 통합 테스트: 테스트 전용 **새 DB**를 만든 뒤 `INFRAVEY_TEST_DATABASE_URL`을 설정하여 `go test -race ./...`를 실행한다. DB를 자동 삭제하지 않으며 운영 DB에 사용하면 안 된다. 환경 변수를 비우면 통합 테스트는 건너뛴다.
- 웹 프록시 테스트는 `npm run build` 이후 `npm run test:standalone`으로 실행한다. 프록시 테스트의 업스트림은 모의 Core이며 전체 배포 테스트는 아니다.
- 실제 확인: 사설 테스트 환경에서 설치 후 별도 Linux 호스트를 등록한다. 서버 상세에 메트릭이 표시되는지, Agent 중지 30초 후 오프라인인지, `run` 재시작 후 같은 서버가 온라인인지, Core 재시작 후 이력이 보존되는지 확인한다.

이 세션의 결과와 제한은 [PROGRESS.md](PROGRESS.md)를 참조한다.
