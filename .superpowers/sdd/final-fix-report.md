# Final Code Review Fix Report

**Date:** 2026-07-18
**Branch:** main
**Files modified:** 3
**Build status:** Go backend: PASS

---

## Changes Made

### 1. [CRIT-1] FULL_REGENERATED never sent by server -- Frontend ALL_COMPLETE handler

**File:** `frontend/src/pages/article/ArticleDetailPage.vue`

**Problem:** Backend `ExecutePhase3Async` sends `ALL_COMPLETE` (not `FULL_REGENERATED`) on full regeneration completion. The frontend had no handler for `ALL_COMPLETE`, so `regeneratingFull` was never set to `false`, leaving the loading spinner stuck forever.

**Fix:** Added a new `case 'ALL_COMPLETE'` in the SSE `onMessage` switch. When `regeneratingFull.value` is true, it treats `ALL_COMPLETE` as equivalent to `FULL_REGENERATED`:
- Sets `regeneratingFull.value = false`
- Shows success message
- Calls `loadArticle()` to refresh data

---

### 2. [IMP-1] UserDescription permanently accumulates on each full regeneration

**File:** `go-backend/internal/service/article.go`

**Problem:** `RegenerateFull` appended supplement info to `article.UserDescription` and persisted to DB. Each repeated regeneration accumulated all previous supplements, degrading prompt quality over time.

**Fix:** Removed the UserDescription mutation and DB `s.store.Update()` from `RegenerateFull`. Instead:
- Modified `ExecutePhase3Async` to accept two new parameters: `supplementInfo string` and `episodeToArchive *model.EpisodeArchiveRequest`
- `ExecutePhase3Async` now loads `article.UserDescription` into `state.UserDescription`, then injects the supplement info **in-memory only** (no DB persistence)
- Updated all 3 callers: `ConfirmOutline`, `ResumeTask`, and `RegenerateFull`

---

### 3. [IMP-2] Memory episode archived before regeneration completes

**File:** `go-backend/internal/service/article.go`

**Problem:** The `ArchiveEpisode` goroutine in `RegenerateFull` fired immediately without waiting for `ExecutePhase3Async` to finish. Episodes were recorded even on failure.

**Fix:** 
- Removed the separate goroutine from `RegenerateFull`
- `RegenerateFull` now builds an `episodeToArchive` request and passes it to `ExecutePhase3Async`
- `ExecutePhase3Async` archives the episode **only on success**, in the completion path (after `saveArticle`, after `ALL_COMPLETE` SSE send, before `sseManager.Complete()`)

---

### 4. [IMP-3] updateChapterContent uses textContent on v-html element

**File:** `frontend/src/pages/article/ArticleDetailPage.vue`

**Problem:** `updateChapterContent` used `el.textContent` to read/write chapter content on a `v-html` element. This stripped all HTML formatting between streaming events, showing unformatted plain text concatenation.

**Fix:** Rewrote `updateChapterContent` to update the reactive data directly:
```typescript
if (!article.value.chapterContents) {
    article.value.chapterContents = {} as Record<number, string>
}
const prev = article.value.chapterContents[section] || ''
article.value.chapterContents[section] = updater(prev)
```
Vue's `v-html="markdownToHtml(...)"` reactivity handles re-rendering automatically. Also removed the now-unused `replaceChapterContent` function.

---

### 5. [IMP-4] regeneratingChapters entirely cleared on SSE error

**File:** `frontend/src/pages/article/ArticleDetailPage.vue`

**Problem:** In `onError` (connection-level), `regeneratingChapters.value = new Set()` cleared ALL chapter loading spinners even on transient network errors.

**Fix:** 
- `onError` now only clears `regeneratingFull.value` and leaves `regeneratingChapters` untouched (server may still be processing)
- `REGENERATION_ERROR` handler now checks `msg.section == null` before clearing `regeneratingFull`, and only deletes the specific section from `regeneratingChapters` when `msg.section` is provided

---

### 6. [IMP-6] Coherence check fragile response parsing

**File:** `go-backend/internal/agent/chapter_orchestrator.go`

**Problem:** The `NEEDS_ADJUST` response parser only handled simple prefix stripping. If the LLM wrapped content in markdown code fences (```), the parsed content would be incorrect or empty.

**Fix:** Enhanced the parser with:
- Markdown code fence detection: strips opening `\`\`\`` (and optional language tag), then strips trailing `\`\`\``
- Falls back to original delimiter stripping (：, :) for non-fenced responses
- Logs the raw response for debugging if parsing still fails, and returns original content unchanged

---

### 7. [IMP-7] No SupplementInfo length validation

**File:** `go-backend/internal/service/article.go`

**Problem:** `SupplementInfo` had no maximum length check, allowing excessively long inputs (100k+ chars) to be injected into LLM prompts, wasting tokens and enabling potential prompt injection.

**Fix:** Added `len([]rune(supplementInfo)) > 5000` check in both `RegenerateChapter` and `RegenerateFull`, returning `ErrParams` with a descriptive message. Also added `sectionIndex <= 0` validation in `RegenerateChapter`.

---

## Files Modified

| File | Changes |
|------|---------|
| `frontend/src/pages/article/ArticleDetailPage.vue` | ALL_COMPLETE handler (#1), reactive updateChapterContent (#4), error handler fix (#5) |
| `go-backend/internal/service/article.go` | ExecutePhase3Async signature change (#2, #3), RegenerateFull fix (#2, #3), validation (#7), caller updates |
| `go-backend/internal/agent/chapter_orchestrator.go` | Coherence check markdown code fence parsing (#6) |

## Issues NOT Fixed

- **CRIT-2 (SSE progress endpoint auth):** Pre-existing security gap, not introduced by regeneration feature -- noted in review but deferred per instructions.
- **IMP-5 (recordConversationTurn blocks HTTP):** Already called inside goroutines, no actual blocking -- determined to be fine as-is.
- **MIN-1, MIN-2, MIN-3, MIN-4:** Minor issues (image placeholders, redundant DOM write, comment typo, indentation) -- not in scope for this fix cycle.
