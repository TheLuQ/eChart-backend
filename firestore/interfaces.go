package firestore

type SheetStore interface {
	GetAllTitles(bandId string) ([]SheetGroup, error)
	SearchByGroupKeys(groupKeys []string, bandId string) ([]Sheet, error)
	GetEtag(bandId string) (string, error)
	AddSheet(sheet *Sheet, bandId string) error
	UpsertSheet(sheet *Sheet, bandId string) error
	RemoveSheet(sheet *Sheet, bandId string) error
}

type EventStore interface {
	AddEvent(event *Event, bandId string) error
	GetShortEventsWithPagination(bandId string, startAfterID string, limit int) ([]Event, error)
	GetEventDetails(bandId string, ids []string) ([]Event, error)
}
