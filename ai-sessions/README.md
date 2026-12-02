# AI sessions

The Claude Code sessions used to build this project, oldest first. API keys and personal details are
redacted in every file.

- **`*.txt`**: exported with Claude Code's `/export`. Tool calls are collapsed the way the terminal
  shows them.
- **[`transcripts/`](transcripts/README.md)**: Markdown converted from the raw session files. These
  are complete: they include tool inputs and results (shortened), messages typed while Claude was
  working, the parts of long sessions that `/export` leaves out after the context was compacted, and
  the subagents' sessions. Thinking, system
  reminders and screenshots are left out.

| Started (Istanbul) | Session | `/export` | Full transcript |
|---|---|---|---|
| 2026-11-30 14:43 | Feature lists from the case, design, architecture and the whole build | [txt](2026-11-30-1443-feature-lists-from-case-txt.txt)¹ | [md](transcripts/2026-11-30-1443-feature-lists-from-case-txt.md), 10 subagents |
| 2026-12-01 11:49 | Domain, service, repository, handler directory structure | [txt](2026-12-01-1149-domain-service-repository-handler-directory-structure.txt) | [md](transcripts/2026-12-01-1149-domain-service-repository-handler-directory-structure.md) |
| 2026-12-01 11:56 | LLM integration test scenarios with the real API | [txt](2026-12-01-1156-llm-integration-test-scenarios.txt) | [md](transcripts/2026-12-01-1156-llm-integration-test-scenarios.md) |
| 2026-12-01 12:17 | UI polish: throughput chart, no brand names in the UI | [txt](2026-12-01-1217-impeccable-chart-polish.txt) | [md](transcripts/2026-12-01-1217-impeccable-chart-polish.md) |
| 2026-12-01 12:23 | A brief the plan couldn't express (Düzce, city matching) | [txt](2026-12-01-1223-duzce-sms-indirim-kuponu.txt) | [md](transcripts/2026-12-01-1223-duzce-sms-indirim-kuponu.md) |
| 2026-12-01 12:25 | Failed recipient retry | [txt](2026-12-01-1225-failed-recipient-retry-in-campaign.txt) | [md](transcripts/2026-12-01-1225-failed-recipient-retry-in-campaign.md) |
| 2026-12-01 13:01 | Final check, architecture diagram | [txt](2026-12-01-1301-excalidraw-architecture-diagram-in-readme.txt) | [md](transcripts/2026-12-01-1301-excalidraw-architecture-diagram-in-readme.md) |
| 2026-12-01 16:26 | README walkthrough, review, fixes and these exports | [txt](2026-12-01-1626-readme-setup-and-case-study-review.txt) | [md](transcripts/2026-12-01-1626-readme-setup-and-case-study-review.md) |
| 2026-12-01 18:56 | A CI failure that was a download timeout, not the code | [txt](2026-12-01-1856-last-ci-run-failure.txt) | [md](transcripts/2026-12-01-1856-last-ci-run-failure.md) |
| 2026-12-02 09:30 | Design critique, channel fallback (SMS, otherwise email), UI fixes from the critique | [txt](2026-12-02-0930-design-critique-channel-fallback-and-ui-fixes.txt) | [md](transcripts/2026-12-02-0930-design-critique-channel-fallback-and-ui-fixes.md), 2 subagents |
| 2026-12-02 13:25 | Requirements check against the case, real API key alone switches from the mock LLM | [txt](2026-12-02-1325-requirements-check-real-api-key.txt) | — |

¹ This session was compacted several times; `/export` only contains what came after the last
compaction. The full transcript has all of it.
