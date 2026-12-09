package settle

import "time"

// Code 是拒絕的錯誤碼（game-rules §11.3）。
type Code uint8

// 錯誤碼。
const (
	InvalidRequest Code = iota + 1
	RoundIDConflict
	TitleUnavailable
	SeedCommitMismatch
	SeedExhausted
	VersionChanged
	UnseenResults
	InsufficientCredits
	RateLimited
	Unavailable
)

var codeNames = [...]string{
	InvalidRequest: "INVALID_REQUEST", RoundIDConflict: "ROUND_ID_CONFLICT", TitleUnavailable: "TITLE_UNAVAILABLE",
	SeedCommitMismatch: "SEED_COMMIT_MISMATCH", SeedExhausted: "SEED_EXHAUSTED", VersionChanged: "VERSION_CHANGED",
	UnseenResults: "UNSEEN_RESULTS", InsufficientCredits: "INSUFFICIENT_CREDITS", RateLimited: "RATE_LIMITED", Unavailable: "UNAVAILABLE",
}

func (c Code) String() string {
	if c == 0 || int(c) >= len(codeNames) {
		return "UNKNOWN"
	}
	return codeNames[c]
}

// Rejection 是一個被拒的請求：積分、已啟用的種子期與序號都沒有改變。
type Rejection struct {
	Code       Code
	Account    *Account      // 目前的種子狀態與餘額；格式錯誤時是 nil
	Round      *Round        // UNSEEN_RESULTS 附帶的那一局
	RetryAfter time.Duration // RATE_LIMITED 的建議等待時間
}

func (r *Rejection) Error() string { return "請求被拒：" + r.Code.String() }
