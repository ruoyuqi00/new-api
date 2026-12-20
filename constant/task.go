package constant

type TaskPlatform string

const (
	TaskPlatformSuno       TaskPlatform = "suno"
	TaskPlatformMusic      TaskPlatform = "music"
	TaskPlatformMidjourney              = "mj"
)

const (
	SunoActionMusic  = "MUSIC"
	SunoActionLyrics = "LYRICS"

	TaskActionMusic             = "musicGenerate"
	TaskActionGenerate          = "generate"
	TaskActionTextGenerate      = "textGenerate"
	TaskActionFirstTailGenerate = "firstTailGenerate"
	TaskActionReferenceGenerate = "referenceGenerate"
	TaskActionRemix             = "remixGenerate"
)

func IsVideoTaskAction(action string) bool {
	switch action {
	case TaskActionGenerate, TaskActionTextGenerate, TaskActionFirstTailGenerate, TaskActionReferenceGenerate, TaskActionRemix:
		return true
	default:
		return false
	}
}

var SunoModel2Action = map[string]string{
	"suno_music":  SunoActionMusic,
	"suno_lyrics": SunoActionLyrics,
}
