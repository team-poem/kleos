# [HISTORY] Kleos

> Agent session provenance — deeds vanish; the record endures.

## 2026-08-03

- MVP 스펙 v0.1 작성 (`spec/kleos-mvp-spec.html`). 트레일러-온리 단계 폐기,
  cwd 비신뢰·canonical repo ID, 원본 불변 + 파생 사본 원칙, 3중 증거 커밋 조인,
  M1~M4 마일스톤과 게이트 확정.

## 2026-08-04 (오전)

- 이름 확정: **Kleos** (κλέος — 기록되어 남는 명성). npm 맨이름 `kleos`는
  typosquat 정책(kleur 유사)으로 차단 → `@team-poem/kleos` 스코프로 결정,
  bin 명령은 `kleos` 유지. GitHub `team-poem/kleos` 개설, npm 2FA(패스키) 등록.
- README 배너 3차 리디자인 끝에 "트로이 목마 청사진" 컨셉 확정 (선각 드로잉
  애니메이션, Didot 워드마크, 영어 전용).

## 2026-08-04 (오후) — 하네스 이식 + M1 인덱서

### 목적

`team-poem/vibe`의 spec 하네스 구조(CLAUDE.md 라우팅 + spec/prd.md +
spec/code/* + spec/history.md)를 이식하고, 스펙 M1(소급 인덱서)을 구현해
실데이터 게이트를 통과시킨다.

### 결정 사항

- **하네스**: vibe의 문서 라우팅·Spec Reference Disclosure·언어 규약·히스토리
  규칙을 그대로 가져오되, 코드 규칙은 frontend/rust 대신 `spec/code/node/`
  (style / errors / testing) 3편으로 재작성. 프로젝트 고유 규칙으로
  "실제 트랜스크립트/manifest를 리포에 커밋 금지" 프라이버시 규칙 추가.
- **스택**: Node >= 18, ESM, **zero runtime dependencies**. 인덱스는 스펙의
  SQLite(index.db) 대신 우선 `index.json` — M1 규모(수십~수백 세션)에서 충분,
  M2에서 필요 시 교체. 원본 transcript 복사는 M1에서 보류(아카이브 용량 판단
  필요) — manifest만 생성, `source.path`로 원본 참조.
- **manifest 스키마 v1**: 스펙 4-3 기반. `cwd`(최빈값)와
  `repo.canonicalId`(git remote 정규화) 분리 기록.

### 진행 단계

1. `spec/` 하네스 문서 작성, MVP 스펙 HTML을 `spec/`으로 이동.
2. `src/transcript.js` — tolerant JSONL 리더 (불량 라인 카운트, no-throw).
3. `src/git.js` — remote URL 정규화(ssh/https/port) + cwd→canonical ID 캐시.
4. `src/manifest.js` — 순수 추출기: 제목(aiTitle), E1 커밋(Bash `git commit`
   tool_use ↔ tool_result의 `[branch sha]` 페어링), PR(pr-link 방어적 필드),
   filesTouched(Edit/Write류, cwd 상대화), 사람 발화 판정, 토큰 합산.
5. `src/indexer.js` — 스캔·manifest 저장·`index.json` 집계(커밋→세션 역맵),
   mtime 기반 증분.
6. `cli.js` — `init` / `index [--all]` / `show <session|sha>` / `help`.
7. 테스트 5건 (`node:test`, 합성 픽스처만): 커밋 추출, git status 오탐 배제,
   사람 발화 판정, 톨러런트 파싱, remote 정규화. 전부 통과.

### 실측 결과 (게이트)

- 이 맥 실데이터: **55개 트랜스크립트 → 55개 인덱싱, 0.3초, 에러 0,
  불량 라인 0, 커밋 조인 19건.**
- 역참조 검증: `kleos show 4db5188` → kleos 자신을 만든 세션을 정확히 반환
  (셀프 도그푸딩 성공). SHA 7건을 로컬 리포에서 `git cat-file`로 실존
  확인 — **확정 링크 오탐 0건. M1 게이트 통과.**
- 실측에서 발견한 스펙과의 차이: `ai-title` 이벤트는 `title`이 아니라
  `aiTitle` 필드 사용. `pr-link`는 이번 샘플 55개에 미출현(방어적 추출기만
  구현해 둠). 이벤트 타입에 `last-prompt`, `mode`, `attachment`,
  `queue-operation`, `agent-name`, `file-history-delta` 등 스펙 미기재 타입
  다수 — tolerant reader로 통과 처리.

### 알려진 이슈 (다음 루프 후보)

1. **커밋의 리포 귀속이 세션 단위**: 세션의 최빈 cwd로 repo를 정하므로, 한
   세션에서 여러 리포에 커밋하면(오늘 이 세션이 실례: dsu-fde 폴더에서
   kleos 리포에 커밋) 커밋이 다른 리포로 귀속된다. → 커밋별로 해당 Bash
   tool_use 이벤트의 cwd를 써서 per-commit repo를 기록해야 함.
2. E2(시간창 교차) / E3(트레일러 훅) 미구현.
3. `kleos watch`(상주 인덱싱), 원본 복사 정책, index.db 전환 검토.

### 인터페이스 계약 (다음 단계로 이어짐)

- `buildManifest(events, {sessionId, sourcePath, resolveRepo}) -> manifest`
  (schemaVersion 1). 추출기는 순수 함수 — M2 뷰어는 manifest/index.json만
  읽으면 된다.
- `index.json`: `{ sessions: {id -> row}, commits: {sha -> [sessionId]}, generatedAt }`.

## 2026-08-04 (루프 2회차) — 커밋 단위 리포 귀속

### 목적

알려진 이슈 1: 커밋 리포 귀속이 세션 최빈 cwd 기준이라, 한 세션이 여러 리포에
커밋하면 오귀속되는 문제 수정.

### 진행·결정

- `effectiveCommandCwd(command, eventCwd)` 추가 — Bash 커맨드의 선두
  `cd <path>`(따옴표·상대경로 처리)를 인식해 커밋의 실효 cwd를 구한다.
  이벤트 cwd는 하네스 작업 디렉토리라 `cd X && git commit` 패턴에서 틀리기 때문.
- `extractCommits`가 커밋별 cwd를 수집하고, `buildManifest`가 커밋별
  `repo`(실효 cwd의 canonical ID, 실패 시 세션 repo 폴백)를 기록.
- `index.json`의 commits 맵 형태 변경: `sha -> [sessionId]` 에서
  `sha -> { sessions: [...], repo }` 로. 인덱스는 재생성 가능하므로 마이그레이션
  없이 `--all` 재색인으로 전환.
- `kleos show <sha>` 출력에 커밋 리포 표기.

### 검증

- 테스트 7건 통과 (cd 프리픽스 4케이스, 커밋별 귀속 픽스처 포함).
- 실데이터 55세션 재색인(0.4s, 에러 0, 커밋 20건). 오귀속 실례였던
  `4db5188`(dsu-fde 세션에서 kleos 리포에 커밋)이
  `github.com/team-poem/kleos`로 정확히 귀속됨을 확인.

### 다음 후보

E2(시간창 교차) 조인, `kleos watch`, E3 트레일러 훅, index.db 전환 검토.

## 2026-08-04 (루프 3회차) — E2 시간창 교차 조인

### 목적

E1 증거가 없는 커밋을 추정 링크로 잡는 E2 조인 구현 (스펙 §5: 세션 repo +
시간창 + 본인 author 교차, E2 단독 = 추정 표기).

### 진행·결정

- `src/git.js` `listUserCommits(cwd, since, until)` — `git log --all
  --since --until --author=<user.email>`. 실패는 전부 빈 배열(best-effort).
- `src/join.js` 신설 — 순수 병합 함수 `mergeCommits`: E2 후보가 기존 커밋과
  sha 프리픽스 일치하면 evidence만 추가(+짧은 sha를 풀 sha로 승격), 아니면
  `time-window` 단독 증거의 추정 커밋으로 합류. `isConfirmed` =
  bash-output/trailer 포함 여부.
- 인덱스 세션 행에 `commits`(확정)/`inferredCommits` 분리, 커밋 엔트리에
  `confirmed` 플래그. `kleos show`가 [confirmed]/[inferred] 표기.
- I/O(git log)는 indexer에, 병합 규칙은 순수 함수에 — 테스트는 병합 규칙만.

### 검증

- 테스트 9건 통과 (병합·증거 승격·추정 합류 픽스처 추가).
- 실데이터: 55세션 1.3초, **21 확정 + 19 추정**, 에러 0. 확정 링크는 확정
  유지(4db5188 [confirmed]). 추정 링크 3건을 `git log -1`로 검증 — 실존·본인
  author·세션 창 내부 확인. 추정 오탐 0(표본).

### 다음 후보

`kleos watch`(상주 인덱싱), E3 트레일러 훅(`kleos init`에 git hook 설치),
M2 로컬 뷰어(세션 타임라인), 원본 복사 정책.

## 2026-08-04 (루프 4회차) — E3 커밋 트레일러 (3중 증거 완성)

### 목적

스펙 §5의 마지막 증거 E3: `Agent-Session` 트레일러의 쓰기(git hook)와
읽기(인덱서 승격) 양방향 구현.

### 진행·결정

- `src/hook.js` — `prepare-commit-msg` 훅 스크립트 + 설치기. 활성 세션 판정은
  "리포 경로의 escaped 트랜스크립트 디렉토리에서 최신 .jsonl mtime 15분 이내"
  휴리스틱. `git interpret-trailers --if-exists doNothing`으로 중복 방지,
  merge/squash 커밋 제외. 남의 훅은 절대 덮어쓰지 않음(marker 검사).
- `kleos init`이 git 리포 안에서 실행되면 훅 자동 설치.
- `listUserCommits`가 커밋별 `Agent-Session` 트레일러를 함께 반환
  (`%x1f`/`%x1e` 구분자).
- `gradeCandidate` (순수 함수): 내 세션 트레일러 = confirmed(trailer),
  남의 세션 트레일러 = 후보 제외(정밀도 향상), 무트레일러 = inferred.

### 검증

- 테스트 11건 통과.
- E3 엔드투엔드는 실 트랜스크립트 오염 방지를 위해 격리 환경(임시 HOME +
  임시 리포 + 합성 세션 파일)에서: 훅 설치(755) → 커밋 → 메시지에
  `Agent-Session: e3test-…` 삽입 확인 → 리더가 trailerSessions로 파싱 확인.
- 실데이터 재색인 회귀 없음. kleos 리포에 훅 실설치(도그푸딩) — 단, 세션
  cwd가 dsu-fde라 kleos 경로 세션이 생기기 전까지 트레일러는 실발화 안 함
  (예상된 동작).

### 다음 후보

`kleos watch`(상주 인덱싱), M2 로컬 뷰어(세션 타임라인 출력·`kleos show`
상세화), 원본 복사 정책, index.db 전환 검토.

## 2026-08-04 (루프 5회차) — M2 진입: 세션 타임라인 열람

### 목적

M2 게이트("실제로 과거 세션을 열어보는가")를 향한 첫 열람 경험:
`kleos show <세션|커밋> --timeline` 터미널 타임라인 (S1 고고학의 CLI 버전).

### 진행·결정

- `src/timeline.js` — 순수 빌더 `buildTimeline(events, {includeTools})`:
  사람 발화(●) / 모델 텍스트(○) / 툴 호출(· , `--tools` 옵트인) / 커밋(✓).
  사이드체인 제외, ISO 타임스탬프 사전순 정렬. 렌더(색·말줄임)는 cli에만.
- `extractCommits`가 커밋별 `timestamp`(tool_result 이벤트 시각)를 함께 기록
  — manifest에도 추가(additive). 타임라인 커밋 마커가 이걸 사용.
- 열람은 manifest의 `source.path` 원본을 읽음 — 원본은 로컬 전용이라는
  전제와 일치(공유 열람은 M3 redacted 사본으로).

### 검증

- 테스트 13건 통과 (타임라인 2건 추가, 커밋 timestamp 필드로 기대값 갱신).
- 실데이터: 이 세션 자체를 열람 — 이름 선정 과정 전체가 사람/모델 교대로
  정확히 렌더됨. 커밋 표기 8 confirmed + 1 inferred로 회귀 없음.

### 다음 후보

`kleos watch`, 웹 뷰어(화면 ①②③), M3 리댁션 엔진 착수, 원본 복사 정책.

## 2026-08-04 (루프 6회차) — M3 리댁션 엔진

### 목적

fail-closed 싱크의 전제인 리댁션 엔진 + 감사 게이트 (스펙 4-5,
게이트: 알려진 패턴 시크릿 잔존 0건).

### 진행·결정

- `src/redact.js` (순수) — 3계층: ① 패턴(sk-/ghp-/AKIA/JWT/xox/Bearer/개인키
  블록/대입문 — 키 이름은 보존하고 값만 마스킹) ② 소스 기반(.env·credentials·
  .pem·id_rsa 류를 만진 tool_result 전체 마스킹 — 미지 포맷 시크릿 방어)
  ③ 홈경로 → `~` (PII). `RULES_VERSION` 상수로 룰 버전 관리, manifest에 기록.
- `src/redactor.js` (I/O) — 세션별 `redacted.jsonl` 생성 + manifest.redaction
  갱신. `kleos redact` / `kleos redact --audit` (잔존 발견 시 exit 1).

### 검증 중 잡은 결함 2건 (audit 게이트의 성과)

1. **audit 도메인 불일치**: 직렬화된 JSON 원문을 스캔하니 이스케이프 `\n`이
   값처럼 매칭되는 오탐 4건 → audit을 리댁터와 같은 도메인(디코딩된 문자열
   값)으로 이동(`auditEvents`). 오탐 소멸.
2. **JSON 구조 키-값 빈틈**: `{"token": "…"}` 형태는 문자열 단독 패턴으로
   안 잡힘 → credential 키 이름 인식 마스킹 추가.

### 검증

- 테스트 20건 통과 (합성 시크릿 픽스처 7건 추가).
- 실데이터 55세션: 마스킹 히트 — home-path 21,382 / credential 330 /
  sensitive-file 9 / github-token 8 / jwt 4 / api-key 3 / aws-key 1.
  `kleos redact --audit` **잔존 0건. M3 리댁션 게이트 통과.**

### 알려진 이슈

- `kleos index --all` 재색인이 manifest.redaction을 초기화하므로 재색인 후
  `kleos redact` 재실행 필요 — 싱크(M3 잔여)가 fail-closed로 걸러줄 예정.

### 다음 후보

M3 잔여: `kleos sync`(S3 호환/git 백엔드, redacted+manifest만 업로드,
fail-closed). 그 외: `kleos watch`, 웹 뷰어.

## 2026-08-04 (루프 7회차) — M3 완성: fail-closed 싱크

### 목적

`kleos sync` — StoreBackend 포트 + fail-closed 업로드로 M3 잔여 완성.

### 진행·결정

- `src/store.js` — StoreBackend 포트. MVP 백엔드는 `file://`(공유폴더/NAS
  셀프호스팅). S3 호환은 같은 포트의 다음 구현. `kleos init --store <url>`로
  `~/.kleos/config.json`에 설정.
- `src/sync.js` — `syncEligibility`(순수, fail-closed): 리댁션 미적용 /
  룰 구버전 / **redacted가 원본보다 오래됨(stale)** 전부 거부.
  업로드 대상은 redacted.jsonl + 공유용 manifest 뿐 — 원본 transcript는
  코드 경로 자체가 없음.
- `kleos sync [--dry-run]` CLI.

### 검증 중 잡은 결함 2건 (스토어 전수 감사의 성과)

1. **manifest 원문 업로드**: cwd·source.path의 홈경로가 그대로 나감 —
   스펙 4-4("공유본에서 cwd 마스킹") 위반 → `sharedManifest()`로 공유 시점에
   경로 마스킹한 사본을 업로드 (로컬 manifest는 로컬 열람용으로 원문 유지).
2. **객체 키 리댁션 누락**: `trackedFileBackups` 같은 경로-키 맵의 키가
   마스킹 안 됨 (10개 세션 잔존) → walk()가 키에도 리댁션 적용.

### 검증

- 테스트 26건 통과 (fail-closed 5케이스, 원본 비업로드, dry-run, 키/공유
  manifest 마스킹).
- 실데이터 엔드투엔드: scratch `file://` 스토어에 55세션 업로드 후 전수 감사 —
  **원본 transcript 0, 홈경로 잔존 0, 시크릿 잔존 0.** stale 게이트는
  실전에서도 발화(진행 중인 라이브 세션이 정확히 거부됨 → 재리댁션 후 통과).

### 남은 조각

M2 웹 뷰어(화면 ①②③), `kleos watch`, S3 백엔드, PR 딥링크(M4).

## 2026-08-04 (루프 8회차) — M2 완성: 웹 뷰어

### 목적

스펙 6-4 뷰어: 세션 목록 · 타임라인 · 커밋 역참조 딥링크(`/c/<sha>`)를
zero-dep `node:http` 서버로.

### 진행·결정

- `src/server.js` — 렌더는 순수 함수(escapeHtml 필수 — 세션 제목·대화 내용은
  사용자 통제 텍스트라 XSS 벡터), I/O는 핸들러에. 라우트: `/`(목록, 최신순),
  `/s/<id>?tools=1`(타임라인, 툴 토글), `/c/<sha프리픽스>`(역참조 + 확정/추정
  배지). `/pr/…`는 pr-link 실데이터 확보 후.
- `kleos serve [--port]` (기본 4747, 127.0.0.1 바인드 — 로컬 전용. 팀 배포는
  M4에서 스토어 기반으로).
- 디자인은 배너와 같은 잉크+골드 팔레트.

### 검증

- 테스트 29건 통과 — XSS 이스케이프(제목에 `<img onerror>` 주입 픽스처),
  합성 아카이브로 3라우트 + 404 스모크.
- 실데이터: `/` 목록에 현재 세션 표시, `/c/4db5188` → confirmed +
  team-poem/kleos, `/s/<이 세션>` 타임라인에 실제 대화 렌더.

### 남은 조각 (M4 영역)

PR 커멘트 딥링크 자동화, S3 백엔드, `kleos watch`, 팀원 온보딩 문서.

## 2026-08-04 (루프 9회차) — kleos watch: 상주 파이프라인

### 목적

스펙 6-1의 `kleos watch`: 파일 워처 기반 "자동 인덱싱 + 리댁션 + 싱크"
사이클로, 자율 진행 가능한 마지막 기술 항목 마무리.

### 진행·결정

- `src/watch.js` — `runCycle`(증분 인덱스 → **변경 세션만** 리댁션 → 스토어
  설정 시 fail-closed 싱크)과 `startWatcher`(fs.watch recursive, .jsonl만,
  디바운스 1.5s, 사이클 직렬화 — 실행 중 이벤트는 완료 후 1회로 합침).
  사이클 실패는 로그만 남기고 데몬 유지.
- `indexTranscripts`가 `indexedIds`를 반환, `redactSessions`에 `only` 필터
  추가 — watch 사이클이 변경분만 처리하는 근거.
- `storeUrl`을 인자로 주입 가능하게 해 테스트가 전역 config에 안 묶이게 함.

### 검증

- 테스트 31건 통과. 워처 이벤트 테스트에서 macOS FSEvents가 "워처 준비 전
  이벤트를 버리는" 레이스 발견 → 테스트에 arm 대기 600ms 삽입으로 해결
  (구현 아닌 테스트 이슈).
- 실데이터: `kleos watch` 기동 → 초기 사이클이 변경 7세션만 인덱스+리댁션,
  55세션 싱크. 증분·직렬화 정상.

### MVP 엔지니어링 완료 선언

M1(3중 증거 인덱서) · M2(타임라인+웹 뷰어) · M3(리댁션+fail-closed 싱크) ·
watch 상주 파이프라인까지 — 스펙의 자율 구현 가능 범위 전부 완료.
남은 것은 사용자/팀 결정이 필요한 M4: npm publish(2FA), 팀 스토어 호스팅
선정(S3 백엔드), 팀원 온보딩, PR 커멘트 딥링크 자동화.

## 2026-08-04 (저녁) — Go 전환

### 목적·판단

언어 토론 결론에 따라 전체를 Go로 재작성. 근거: 스펙 6-4가 뷰어를 "단일
바이너리 웹서버"로 정의, watch 데몬+서버 동시성, `go install`/brew 배포.
JS MVP는 가설 검증용 1차 구현으로 역할 완료 (git 이력에 보존).

### 구조

- `main.go` 스텁 + `pkg/` 도메인 패키지: transcript(스키마리스 Event),
  manifest(순수 추출기, **JSON은 schema v1과 바이트 호환**), gitx(best-effort
  git + E3 훅), join(증거 병합), archive(인덱서·레이아웃), redact(3계층 +
  audit), syncer(StoreBackend 포트 + fail-closed), timeline, viewer
  (html/template 컨텍스트 이스케이프), watcher(폴링 — fsnotify 의존성 대신
  stdlib, 수백 파일 mtime 스캔은 무시 가능한 비용).
- **표준 라이브러리 외 의존성 0** 유지. 워처는 FSEvents 대신 3초 폴링.
- Go RE2 제약: 대입문 리댁션의 백레퍼런스(\3)를 따옴표별 대안 패턴으로 재작성.

### 검증

- `go vet` 클린, `go test -race ./...` 9패키지 전부 통과 (JS 테스트 스위트
  전량 포팅: 커밋 페어링, cd-prefix, 증거 그레이딩, 리댁션 3계층, fail-closed
  5케이스, 원본 비업로드, XSS 픽스처, 워처 사이클).
- 실데이터 게이트: 55세션 2.0초 재색인(28 확정+23 추정 — 오늘 세션 증가분
  반영), `show 4db5188` 역참조 동일, redact→audit 잔존 0, sync dry-run에서
  라이브 세션 stale 거부 재현, 타임라인·뷰어 라우트 스모크 통과.
- JS 구현부(cli.js·src·test·package.json) 및 spec/code/node 제거,
  spec/code/go 3편으로 교체. npm 배포 경로는 폐기 — 배포는
  `go install github.com/team-poem/kleos@latest` (brew tap은 M4에서).

## 2026-08-07 — M4: S3 호환 팀 스토어 백엔드

### 목적

M4(팀 파일럿)의 선결 조건. 스펙 6-3이 "StoreBackend 포트, MVP는 S3 호환 오브젝트
스토리지 1종(셀프호스팅 전제)"으로 못박아 뒀는데 구현은 `file://` 하나뿐이었다.
팀원 2~3명이 각자 로컬에서 싱크하려면 마운트 공유 폴더가 아닌 실제 오브젝트
스토어가 필요하다.

### 진행·결정

- `pkg/syncer/s3.go` — 기존 `Store` 포트의 두 번째 구현. **AWS SDK를 쓰지 않고
  SigV4를 직접 작성**했다. 의존성 0은 이 도구의 성립 조건에 가깝다(감사 가능한
  단일 바이너리). SDK를 넣으면 트랜지티브 트리가 수십 개 붙는다.
- URL 문법: `s3://<bucket>[/<prefix>][?region=&endpoint=&pathStyle=]`.
  `endpoint=`가 "S3 호환"을 실현하는 스위치 — MinIO/R2/Ceph는 같은 서명 요청을
  받는다. 커스텀 엔드포인트는 path style이 기본(셀프호스팅에 와일드카드 DNS가
  없는 경우가 대부분), AWS는 virtual-host style.
- 자격증명은 env(`AWS_ACCESS_KEY_ID`/`SECRET`/`SESSION_TOKEN`) → `~/.aws/credentials`
  (`AWS_PROFILE`) 순. **kleos는 자격증명을 스스로 저장하지 않는다** — config.json에
  들어가는 건 스토어 URL뿐. SSO/role provider는 SDK 영역이라 지원하지 않는다.
- 서명 대상 헤더는 "요청에 이미 붙어 있는 헤더 전부"로 정의해, 호출자가 헤더를
  세팅하는 것만으로 서명 집합을 통제하게 했다(테스트 벡터 재현이 가능한 이유).
- 경로는 RFC 3986으로 한 번만 인코딩(S3 규칙). URL을 우리가 인코딩해 만들었으므로
  서명 시에는 `EscapedPath()`를 그대로 쓴다 — 다시 escape하면 `%`가 이중 인코딩된다.
- 실패는 fail-closed 유지: 업로드 에러는 `syncer.Run`에서 즉시 상향 전파(부분
  업로드 후 성공 보고 금지). CLI는 한 줄 에러 + exit 1.

### 검증

- `go vet` 클린, `go test -race ./...` 전 패키지 통과. 신규 케이스 9건:
  **AWS 공개 테스트 벡터 `get-vanilla` 서명 일치**(구현이 자기 자신이 아니라
  스펙에 고정된다), 세션 토큰 서명 포함, RFC 3986 이스케이프, URL 파싱 4형태
  (AWS/커스텀 엔드포인트/강제 path style/virtual-host), httptest 업로드 왕복
  (경로·바디·payload 해시·Content-Type·Authorization), 403 에러 문구, 스토어
  실패의 `Run` 전파, `~/.aws/credentials` 프로필 파싱.
- 기존 `TestNewStoreRejectsUnknownSchemes`가 "s3://는 미지원"을 단언하고 있어
  `gs://`로 교체(이번 변경으로 전제가 뒤집힌 테스트).
- 도그푸딩: 스크래치에 가짜 S3 수신 서버를 띄우고 실제 바이너리로
  `kleos init --store 's3://team-archive/kleos?endpoint=http://127.0.0.1:9099'`
  → `sync`. **73세션 146객체 0.16초 업로드, 원본 transcript 0건, 공유 manifest
  홈경로 잔존 0건**, 진행 중이던 라이브 세션 1건은 stale 게이트로 정확히 거부.
  죽은 엔드포인트·자격증명 부재 두 실패 경로 모두 한 줄 에러 + exit 1 확인.
  (검증 후 스크래치 스토어는 실제 대화 사본이므로 즉시 삭제, config 원복.)

### 다음으로 이어지는 계약

`kleos serve`는 아직 **로컬 아카이브**만 읽는다. 팀원이 남의 세션을 열려면
뷰어가 스토어(`s3://`/`file://`)를 읽는 경로가 필요하다 — 읽기 쪽 포트
(`Store.Get`/`List`)는 미구현이고, PR 커멘트 딥링크(`/pr/<repo>/<n>`)가 가리킬
호스팅 뷰어도 여기에 의존한다. M4 남은 항목: 뷰어의 스토어 읽기, PR 딥링크
자동화, 팀원 온보딩 문서.

## 2026-08-07 — M4: 스토어 읽기 포트 + 팀 스토어 뷰어

### 목적

S3 백엔드로 업로드는 되지만 **아무도 그걸 읽을 수 없었다**. `kleos serve`는
로컬 아카이브만 읽었고, M4의 게이트("남의 세션 링크 클릭 발생")는 남의 세션을
열 수 있어야 성립한다. 포트의 읽기 절반을 만들고 뷰어를 그 위에 얹었다.

### 진행·결정

- `Store` 포트에 `Get(relPath)` / `List(prefix)` 추가. 쓰기·읽기를 **한 포트**로
  둔 이유: 두 백엔드 모두 양쪽을 할 수 있고, 쓸 수만 있고 읽을 수 없는 스토어는
  팀에게 무용하다. `ErrNotFound` 센티널을 도입해 "그 객체가 없다"와 "스토어가
  고장났다"를 뷰어가 404/500으로 구분한다.
- `file://`는 WalkDir, `s3://`는 ListObjectsV2 + `continuation-token` 페이지네이션
  (XML은 `encoding/xml`, 우리가 행동하는 필드만 정의 — 나머지는 통과). 서명 로직은
  PUT/GET 공통 `do()`로 정리했다(업로드 경로도 이걸로 흡수).
- **스토어에는 index.json이 없다.** 공유되는 건 세션별 manifest·redacted뿐이라,
  읽는 쪽이 매니페스트를 모아 인덱스를 메모리에 재구성한다. 인덱스 집계 로직이
  두 벌이 되지 않도록 `archive.Index.Add`로 뽑아내고 `IndexFromManifests`를 추가 —
  로컬 인덱서와 스토어 리더가 같은 등급 판정(확정/추정)을 쓴다.
- 뷰어에 `Source` 포트 도입: `Local(root)`(원본 트랜스크립트 열람) /
  `FromStore(store, label)`(redacted 사본 열람). `Server`는 `Root` 대신 `Source`를
  받는다. **라우트는 양쪽이 동일** — PR에 붙인 `/c/<sha>` 링크가 누가 눌러도 같은
  방식으로 풀리는 것이 목적이다. 헤더에 어느 아카이브를 보고 있는지 배지로 표시.
- 스토어 인덱스는 30초 TTL 캐시(목록 1회 = LIST 1 + 세션 수만큼 GET). 팀원이 새로
  싱크하면 재기동 없이 TTL 뒤에 나타난다.
- `transcript.ReadFrom(io.Reader)` 추가 — 파일 전용이던 파서를 스토어에서 받은
  바이트에도 쓴다. `Read`는 이제 그 위의 얇은 래퍼.
- CLI: `kleos serve [--store [url]]`. 인자 없는 `--store`는 설정된 스토어.

### 검증

- `go vet` 클린, `go test -race ./...` 전 패키지 통과. 신규 케이스 11건 —
  스토어 소스가 팀 세션을 목록·타임라인·커밋 딥링크로 서빙(제목 XSS 이스케이프
  포함), redacted 미싱 시 404 + 안내, 무관한 객체 무시, 인덱스 캐시와 TTL 만료,
  스토어 장애 시 404, 로컬 원본 부재 처리, `file://` Get/List/ErrNotFound,
  s3 Get/404→ErrNotFound, s3 List 페이지네이션 + 프리픽스 제거.
- 도그푸딩: 실제 팀 스토어(74세션)를 `file://`와 `s3://`(인프로세스 S3 응답기)
  **두 경로로 렌더 — 결과 동일**. 인덱스 74세션/72커밋 재구성, 타임라인은
  redacted.jsonl에서 120KB 렌더(이스케이프 177건), `/c/<sha>` 확정 링크 200,
  없는 커밋·세션 404. s3 리스팅은 50+50+48로 3페이지 페이지네이션이 실제로 돌았다.
  (`kleos serve` 데몬 기동은 이 환경에서 차단돼, 리스너 없이 핸들러를 직접
  호출하는 스크래치 하네스로 검증했다.)

### 다음으로 이어지는 계약

이제 "남의 세션을 여는 URL"이 존재한다 — M4의 PR 딥링크는 이 뷰어를 가리키면
된다. 남은 것: `/pr/<repo>/<n>` 라우트(매니페스트의 pr-link 증거를 씀)와 PR
커멘트 자동 게시, 팀원 온보딩 문서. 뷰어를 팀 내부망에 띄우는 배포 형태
(바인드 주소·인증)는 아직 로컬 127.0.0.1 고정이라 팀 파일럿 전에 결정이 필요하다.

## 2026-08-07 — M4: PR 딥링크 + 팀원 온보딩 문서

### 목적

스펙 6-4의 마지막 화면(`/pr/<repo>/<n>` — "PR 커멘트에 박는 딥링크")과, M4 게이트
("2~3명 온보딩, 남의 세션 링크 클릭 발생")를 실제로 밟을 수 있게 하는 문서.

### 진행·결정

- `pkg/prlink` 신설 — PR 정체성을 한 곳에 모았다. `ParseRef`는 사람들이 실제로
  붙여넣는 형태를 받는다(PR url / `org/repo#12` / `#12` / `12`).
  `FromManifest`는 pr-link 증거에서 ref를 뽑되 **url의 repo가 세션 repo를 이긴다** —
  체크아웃하지 않은 리포에 PR을 여는 세션이 실제로 있다(도그푸딩에서 확인).
- 인덱스에 PR 역참조 맵 추가(`prs`, 키 `github.com/org/repo#12`). schema v1
  index.json에 대해 **가산적**이다 — 옛 인덱스에는 없고, `LoadIndex`가 nil 맵을
  채워주며, `kleos index --all` 한 번으로 생긴다. manifest(공유 산출물)는 손대지 않았다.
- `Find`의 우선순위: 명시적 PR 형태(`#12`, url, `org/repo#12`)는 즉시 PR 조회.
  그 외에는 세션 → 커밋 → (아무도 안 가져가면) 맨숫자 PR. **sha 프리픽스와 PR
  번호가 충돌하면 커밋이 이긴다** — 사람들이 더 자주 붙여넣는 게 sha이고, `#12`라는
  모호하지 않은 형태가 따로 있다. 테스트로 이 우선순위를 고정했다.
- 뷰어에 `/pr/{owner}/{repo}/{number}`와 짧은 형태 `/pr/{number}` 라우트.
- `kleos pr-comment <pr> [--post] [--viewer <url>]` — 기본은 **출력만**.
  남의 PR에 글을 다는 건 명시적 행위라 `--post`를 요구하고, 게시는 `gitx`가 git을
  부르듯 `gh` CLI에 위임한다(GitHub 클라이언트를 벤더링하지 않음, 기존 인증 재사용).
  뷰어 URL은 `--viewer` → config(`kleos init --viewer`) → `http://127.0.0.1:4747` 순.
- 코멘트의 세션 제목은 마크다운 이스케이프한다 — 사용자 텍스트가 **남의 PR**에
  들어가는 자리다.

### 검증

- `go vet` 클린, `go test -race ./...` 11패키지 전부 통과. 신규 케이스 14건 —
  ParseRef 9형태, Key/Slug, FromManifest 중복 제거·url repo 우선, 코멘트 딥링크·
  제목 이스케이프·빈 결과, 인덱스 PR 역참조·다중 세션·URL 보존, Find 우선순위
  (충돌 시 커밋 우선, `#`은 PR), 옛 index.json 호환, JSON 라운드트립,
  뷰어 `/pr` 200 + 크로스리포/미존재 404.
- **테스트가 버그 1건을 잡았다**: repo 없는 ref의 코멘트 푸터가 `/pr//1`로
  깨졌다 → `Ref.ViewerPath`로 짧은 형태(`/pr/1`)를 내고 뷰어도 그 라우트를 받는다.
- 도그푸딩(실데이터): 74세션 재색인 → pr-link 증거 2건(`Obsidian-Vault#32`, `#33`)
  인덱싱, `kleos show '#32'` 역참조 성공, `pr-comment <url> --viewer https://kleos.internal`
  이 세션 딥링크가 박힌 마크다운 출력. 뷰어 `/pr/amazon7737/Obsidian-Vault/32`와
  `/pr/32` 200(세션 링크 포함), 다른 리포·없는 번호 404.

### 발견 — 데몬 버전 스큐 (운영 이슈)

도그푸딩 중 `~/.kleos/archive/index.json`에서 `prs`가 계속 사라졌다. 원인은
**구버전 바이너리로 떠 있는 사용자의 `kleos watch` 데몬**이 변경 감지 때마다
옛 스키마로 인덱스를 덮어쓴 것. 코드 결함이 아니라 배포 문제다(그래서 검증은
데몬이 소유하지 않는 별도 root에 색인해 진행했다). 온보딩 문서의 트러블슈팅에
"업그레이드 후 watch 재시작"으로 명시했다. 사용자 데몬은 건드리지 않았다.

### 문서

`docs/team-onboarding.md` — 새 팀원이 스토어·뷰어 URL 두 개만 받아 시작하는
절차(설치·init·index --all), 공유 절차(redact → audit → sync → watch)와
**업로드되지 않는 것**의 근거, 남의 세션 읽는 법(라우트 표·확정/추정 등급),
PR 코멘트, 그리고 실제로 겪은 실패 4종의 트러블슈팅. README에 링크와 PR 코멘트
예시 추가.

### 남은 것

M4의 코드 조각은 끝났다. 남은 건 파일럿 실행(2~3명 온보딩 → 게이트 관측)과,
사용자 답변 대기 중인 **뷰어 바인드 주소·인증 방침**(현재 127.0.0.1 고정, 지시대로
건드리지 않음).

## 2026-08-07 — M4 리뷰 준비: PR 개설 + 자체 리뷰 수정

### 목적

M4 스택(`m4/s3-backend` → `m4/store-read`)을 리뷰 가능한 상태로 만든다. 두 브랜치는
포함 관계라 PR 하나로 묶었다 — github.com/team-poem/kleos#1 (`m4/store-read` → `main`).

### 자체 리뷰에서 나온 것 (3건, 전부 수정)

- **s3 쿼리 서명 불일치.** 전송은 `url.Values.Encode`(공백 → `+`), 서명은
  `canonicalQuery`(공백 → `%20`)로 서로 다른 인코딩을 썼다. 지금 스토어 키에는
  공백이 없어 드러나지 않았지만, continuation-token은 스토어가 주는 불투명 문자열이라
  언제든 밟을 수 있는 잠재 버그다. 양쪽이 `encodeQuery` 하나를 공유하게 하고,
  "보낸 쿼리 == 서명한 쿼리"를 테스트로 고정했다.
- **`pr-comment`가 플래그 값을 PR로 읽었다.** `kleos pr-comment --viewer <url> 159`가
  `<url>`을 인자로 집어 usage 에러로 끝났다. `positionalArg(args, valueFlags...)`가
  값 플래그의 다음 인자를 건너뛴다. `runShow`의 중복 루프도 이걸로 통일. 테이블
  테스트 7케이스로 고정(`pkg/cli` 첫 테스트 파일).
- **repo 없는 ref로 `--post`.** `gh pr comment 77 --repo ""`가 나가 gh의 모호한
  에러로 떨어졌다. 이제 "PR url이나 org/repo#77을 달라"고 먼저 말한다.
  (가짜 HOME에 합성 index.json을 깔고 실제 바이너리로 두 경로 확인.)
- 곁다리: `Server` 독스트링이 `prTmpl` 위에 잘못 붙어 있던 것 제자리로,
  README의 PR 코멘트 예시가 실제 렌더(프롬프트 수가 다음 줄)와 달라 맞췄다.

### 검증

`gofmt -l` 무출력, `go vet` 클린, `go test -race ./...` 12패키지 전부 통과
(`pkg/cli` 신규). 신규 케이스 8건.

### 남은 것 (사용자 결정 대기 — PR 본문 체크리스트와 동일)

뷰어 바인드 주소·인증 방침(127.0.0.1 고정 유지 중) / 업그레이드 후 사용자
`kleos watch` 데몬 재시작(구버전이 index.json의 `prs`를 계속 지운다 — 이번에도
사용자 아카이브에서 `#32` 역참조가 비어 있는 것으로 재확인, 데몬은 건드리지 않음) /
파일럿 실행.

## 2026-08-09 — file:// 스토어 object key confinement

### 목적

`file://` 스토어가 호출자가 전달한 object key를 그대로 로컬 경로와 결합하던
경계를 보강했다. 잘못된 key가 설정된 스토어 루트 밖의 파일을 읽거나 쓰기 전에
거부되고, 기존 `sessions/<id>/manifest.json` 및 `redacted.jsonl` 경로는 그대로
동작해야 했다.

### 진행·결정

- `fileStore.resolve`를 추가해 빈 key, 절대 경로, Windows drive prefix, 역슬래시,
  빈 경로 segment, `.` 및 `..` segment를 모두 filesystem 접근 전에 거부한다.
- `Upload`와 `UploadData`는 검증된 경로에만 디렉터리를 만들고, `Get`도 같은 순수
  경로 검증을 통과한 뒤에만 파일을 읽는다. S3 key 동작은 변경하지 않았다.
- table-driven 합성 테스트는 모든 거부 key를 세 연산에 적용하고, 외부 sentinel
  파일이 변하지 않으며 스토어 루트조차 생성되지 않는 것을 확인한다. 실제
  transcript, manifest, 자격 증명이나 사용자 홈 출력은 사용하지 않았다.

### 검증

- `go test -race ./pkg/syncer` 통과.
- `go vet ./...` 및 `go test -race ./...` 전체 저장소 검증 통과.

### 이슈·다음 계약

샌드박스 내부 첫 race 실행은 시스템 Go build cache 접근 제한으로 시작되지 않아,
동일 명령을 허용된 로컬 검증 환경에서 다시 실행했다. 향후 file-store 연산을
추가할 때도 object key는 `resolve`를 먼저 통과해야 하며, 외부 경로 접근을
허용하는 예외 경로를 만들지 않는다.

## 2026-08-09 — M4: localhost 교차 사용자 딥링크 합성 통합 테스트

### 목적

팀 스토어 뷰어와 PR 코멘트 딥링크는 각각 테스트됐지만, 코멘트가 만든 링크를
서로 다른 클라이언트가 같은 localhost 뷰어에서 여는 경로는 한 테스트로 연결돼
있지 않았다. 실제 transcript나 외부 저장소 없이 이 경계를 회귀 테스트로 고정했다.

### 진행·결정

- 기존 합성 팀 스토어 fixture와 하나의 `httptest` 서버를 재사용해 PR 코멘트가
  생성한 `/s/s1` 링크를 추출하고, 독립적인 HTTP 클라이언트 두 개가 같은 링크를
  열도록 했다.
- 팀 스토어의 `redacted.jsonl`에는 공개 가능한 합성 문구를 넣고, 방어 검증용
  `transcript.jsonl`에는 별도 합성 문구를 넣었다. 두 클라이언트 모두 redacted
  문구만 보고 원본 역할의 문구는 보지 못해야 한다.
- 테스트는 실제 2~3명 파일럿을 대체하지 않는다. localhost-only 정책에서 코드가
  보장할 수 있는 딥링크·스토어 읽기·redacted-only 경계만 검증한다.

### 검증

- `gofmt` 및 `go vet ./...` 통과.
- `go test -race ./...` 전 패키지 통과.
- 실제 transcript, 자격 증명, 외부 팀 스토어, PR 게시나 production 동작은 사용하지
  않았다.

### 다음으로 이어지는 계약

M4 완료 증거는 여전히 실제 참여자 2~3명이 각자의 localhost 뷰어에서 공유된 세션
링크를 클릭한 결과다. 파일럿 기록에는 날짜, 참여자 별칭, 링크 경로, 성공/실패와
redacted 팀 스토어 확인만 남기며 transcript 본문·자격 증명·원시 manifest는 남기지
않는다.

## 2026-08-09 — 오래된 watch/index writer 버전 충돌 감지

### 목적

업그레이드 뒤에도 이전 바이너리의 `kleos watch`가 남아 있으면 새 `index.json`의
PR 역참조 필드를 모르는 구조로 다시 써 링크가 사라질 수 있었다. 새 writer가 이
상태를 정상 갱신으로 덮어 원인을 숨기기 전에 감지하고 안전한 복구 절차를 안내한다.

### 진행·결정

- schema-v1 index에 선택적인 `writerVersion` 신호를 추가했다. 구형 reader와 신호가
  없는 기존 index는 계속 읽을 수 있고, 명시적인 `kleos index --all`은 현재 신호로
  index를 재생성한다.
- resident watch 경로는 기존 index의 신호가 없거나 현재 바이너리와 다르면 쓰기 전에
  실패한다. 오류는 모든 watch 중지, 업그레이드, 전체 index 재생성, watch 재시작을
  순서대로 안내한다.
- 새 index를 만든 뒤 구형 writer가 `writerVersion`과 PR map을 제거한 상황을 합성
  회귀 테스트로 만들었다. guard가 오래된 파일을 다시 쓰지 않아 충돌 증거를 숨기지
  않는 것도 확인했다.

### 검증

- `go test -race ./pkg/archive ./pkg/watcher` 통과.
- `gofmt`, `go vet ./...`, `go test -race ./...` 통과.
- 실제 archive, transcript, 자격 증명, 실행 중인 프로세스는 읽거나 변경하지 않았다.

### 다음으로 이어지는 계약

writer 충돌 감지는 프로세스를 자동 종료하거나 private archive를 파괴적으로 고치지
않는다. 운영자는 오류에 적힌 안전한 순서로 단일 업그레이드 writer를 다시 시작해야
하며, 저장된 index 신호와 합성 회귀 테스트가 이후 필드 추가에도 같은 경계를 지킨다.

## 2026-08-09 — CLI 값 플래그 선행 검증과 합성 실행 seam

### 목적

`init`, `serve`, `pr-comment`의 값 플래그가 값을 빠뜨리거나 알 수 없는 플래그를
받았을 때 설정 파일, archive, listener, PR 조회·게시 경로에 들어가기 전에 명확한
사용법 오류를 반환하도록 만들었다. 문서에 있는 정상 명령 동작은 유지해야 했다.

### 진행·결정

- 세 명령에 순수 argument parser를 두고 `--store`, `--viewer`, `--port`의 필수 값을
  검증했다. 알 수 없는 플래그와 허용되지 않은 위치 인자도 영어 오류로 거부한다.
- `serve --store`는 값이 없으면 저장된 팀 스토어 설정을 쓰는 기존 문서 계약이므로
  계속 허용했다. `--port`는 listener 시작 전에 1~65535 범위의 숫자인지 확인한다.
- `init`에는 합성 archive root, stdout, hook installer를, `serve`에는 stdout과
  listener를 주입하는 최소 seam을 추가했다. table-driven 테스트는 잘못된 인자에서
  archive와 hook/listener가 전혀 건드려지지 않고, 정상 합성 실행의 출력과 주소가
  유지되는지 확인한다.
- `pr-comment`는 순수 parsing을 archive 조회보다 먼저 끝내며, 테스트는 값 없는
  `--viewer`가 index 접근 오류보다 먼저 반환되는 것을 확인한다. 실제 코멘트 게시,
  네트워크 listener, 자격 증명, transcript 또는 사용자 홈 데이터는 사용하지 않았다.

### 검증

- `go test -race ./pkg/cli` 통과(패키지 테스트 1.511초 및 최종 전체 실행 1.509초).
- `go vet ./...` 통과.
- `go test -race ./...` 전 패키지 통과.
- `git diff --check` 통과.
- 최초 sandbox 내부 targeted 실행은 시스템 Go build cache 접근 제한으로 시작되지
  않아, 동일 명령을 허용된 로컬 검증 환경에서 다시 실행했다.

### 다음으로 이어지는 계약

새 CLI 플래그는 side effect 코드에서 즉석 검색하지 않고 해당 명령의 parser에서
먼저 허용 여부와 값을 검증한다. 선택적 값 플래그는 help의 공개 계약과 parser가
함께 표현해야 하며, 필수 값 플래그 뒤에 다른 플래그가 오면 값으로 소비하지 않는다.

## 2026-08-10 — 이슈 #3·#4·#5 수정본을 현재 main으로 통합

### 목적

`codex/m4-localhost-deeplink-test`에 쌓인 네 커밋(이슈 #3·#4·#5 수정 + M4 딥링크
합성 테스트)은 PR #2가 머지되기 전의 main(`a0455e5`)을 베이스로 하고 있었다.
그 사이 main은 `a270901`로 올라가면서 `54d2948`(pr-comment 인자 파싱 수정,
repo 없는 `--post` 가드)을 포함했고, 이슈 #5 수정본이 **같은 함수를 독립적으로
다시 썼다**. 그대로 두면 통합 시 충돌하거나 더 나쁘게는 `54d2948`의 수정이 조용히
사라진다. 로컬 통합 브랜치 `integration/loopx-issues-345`에서 실제로 합쳐 보고
어떤 결정이 필요한지 확정하는 것이 목적이다.

### 진행·결정

- `origin/main`(`a270901`)에서 브랜치를 떼고 네 커밋을 순서대로 cherry-pick 했다.
  충돌은 `spec/history.md`(양쪽이 각자 새 섹션을 덧붙임 — 둘 다 보존)와
  `pkg/cli/cli.go`·`pkg/cli/cli_test.go` 두 곳에서 났다.
- `runPRComment`은 이슈 #5의 `parsePRCommentArgs`를 택했다. 이 파서는 `--viewer`의
  값을 명시적으로 소비하므로 `54d2948`이 고친 버그를 그대로 포함하면서, 값 누락과
  알 수 없는 플래그까지 archive를 읽기 전에 거부한다. 즉 상위 호환이다.
- `positionalArg`는 남겼다. `runShow`가 계속 쓴다. 반면 `flagValue`는 이슈 #5
  수정으로 호출자가 전부 사라져 죽은 코드가 되므로 지웠다.
- repo 없는 `--post` 가드(`postComment`의 `ref.Repo == ""`)는 양쪽이 겹치지 않아
  그대로 살아남았다.
- 테스트 파일은 두 브랜치가 각각 독립적으로 `pkg/cli/cli_test.go`를 새로 만든
  상태였다. 이름 충돌이 없어 양쪽 함수를 모두 합쳤다.
- **`TestParsePRCommentArgs`에 케이스를 하나 추가했다.** 기존 케이스는 ref가 값
  플래그보다 *앞*에 오는 배치(`... #12 --post --viewer <url>`)만 덮고 있어서,
  `54d2948`이 실제로 고친 회귀(`--viewer <url> 159` — ref가 값 플래그 *뒤*)를
  고정하는 케이스가 통합 후 사라질 뻔했다. `ref after a value flag`로 다시 박았다.

### 검증

- `gofmt -l .` 무출력, `git diff --check` 통과.
- `go build ./...`, `go vet ./...` 통과.
- `go test -race -count=1 ./...` 12개 패키지 전부 통과.

### 남은 것

이 브랜치는 로컬 전용이다. push·PR·머지·이슈 종료는 사용자 승인 대기 항목으로
LoopX에 게이트로 기록해 두었다. 통합 자체가 검증되었을 뿐, main에 올릴지는
사용자 결정이다.
