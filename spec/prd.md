# Kleos PRD (요약)

> 원문 스펙: `spec/kleos-mvp-spec.html` (v0.1 Draft, 2026-08-03). 이 문서는
> 에이전트가 매 작업 전 읽는 요약본이다. 상세 수치·스키마·UI는 원문을 본다.

## 한 줄 정의

AI 에이전트 세션(대화)을 자동 수집·정규화해 팀 아카이브에 쌓고, **커밋/PR에서
클릭 한 번으로 그 코드를 만든 원본 대화를 열람**하게 한다.

κλέος — deeds vanish; the record endures. git이 "무엇이 바뀌었나"를 기록하면,
kleos는 "왜 그렇게 바뀌었나"를 기록한다. git을 대체하지 않고 옆에 얹힌다.

## 문제

에이전트가 짠 코드의 의도·맥락(요구, 버린 대안, 선택 이유)은 커밋이 아니라
세션 안에 남는데, 그 기록은 각자 로컬 `~/.claude/projects/*.jsonl`에서
휘발된다 — 검색 안 되고, 공유 안 되고, 커밋과 연결 안 된다.

## 스코프

**In**: Claude Code 트랜스크립트 수집·로컬 아카이브 / 세션→리포·브랜치·커밋·PR
매핑(manifest) / 시크릿 리댁션 후 팀 스토어 동기화 / 웹 뷰어(목록·타임라인·역참조).

**Out (MVP에서 안 함)**: 하네스 설정 형상관리, 조직 에이전트 레지스트리,
세션 품질 평가, GitHub 대체.

## 설계 결정 (전제)

1. 커밋 트레일러는 독립 단계가 아니라 조인 보강재다.
2. `cwd`는 조인 키로 쓰지 않는다. 리포 정체성은 remote 기반 canonical ID
   (`github.com/org/repo`)로 정규화한다.
3. **원본 트랜스크립트는 불변 보존**. 해석(manifest)·가공(리댁션)은 파생
   사본에만 적용한다.
4. 파서는 tolerant reader — 모르는 이벤트/필드는 버리지 않고 통과시킨다.
5. 싱크는 fail-closed — 리댁션 미적용이면 업로드 거부.

## 커밋↔세션 조인 (3중 증거)

- E1 Bash 출력 파싱 (tool_use `git commit` + tool_result에서 SHA) — 확정, 소급 가능
- E2 컨텍스트 교차 (repo+branch+시간창∩git log) — 추정, 소급 가능
- E3 커밋 트레일러 `Agent-Session: <id>` — 확정, 신규만

E1/E3 = 확정 링크, E2 단독 = 추정 링크(UI에서 구분).

## CLI

`kleos init` / `kleos index [--all]` / `kleos watch` /
`kleos show <commit|pr|session>` / `kleos sync [--dry-run]` /
`kleos redact --audit`

## 아카이브 레이아웃

```
archive/sessions/<sessionId>/
  transcript.jsonl   # 원본 복사, 불변, 로컬 전용
  manifest.json      # 파생 메타데이터 (schemaVersion 1, 재생성 가능)
  redacted.jsonl     # 공유용, 리댁션 적용, 유일한 업로드 대상
archive/index.db     # manifest 집계, 재생성 가능
```

## 마일스톤과 게이트

- **M1 인덱서**: `kleos index --all` 소급 인덱싱, manifest+인덱스.
  게이트: 확정 링크 오탐 0건(본인 로컬 전수 눈검사).
- **M2 로컬 열람**: `kleos show` + 로컬 뷰어. 게이트: 2주 도그푸딩, 주 1회 이상
  실사용. **여기서 본인도 안 열어보면 가설 기각.**
- **M3 리댁션+싱크**: fail-closed 싱크. 게이트: 알려진 패턴 시크릿 잔존 0건.
- **M4 팀 파일럿**: 2~3명 온보딩. 게이트: 남의 세션 링크 클릭 발생.

## 리스크 요점

트랜스크립트 포맷 변경(방어적 파서로 대응) / 시크릿 유출(fail-closed·셀프호스팅) /
수요 가설 오류(M2 게이트에서 조기 기각).
