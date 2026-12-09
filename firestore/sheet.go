package firestore

import (
	"crypto/sha1"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"github.com/TheLuQ/eChart-backend/matcher"
)

const sheetStorageBaseURLEnv = "SHEET_STORAGE_BASE_URL"
const sheetStorageBucketEnv = "SHEET_STORAGE_BUCKET"
const DEFAULT_SHEET_STORAGE_BASE_URL = "https://storage.googleapis.com"

var groupKeySeparatorRegex = regexp.MustCompile(`[^a-z0-9]+`)

type Instrument struct {
	Name    string `firestore:"instrument_name_en" json:"instrument_name_en"`
	NamePol string `firestore:"instrument_name_pol" json:"instrument_name_pol"`
	Voice   string `firestore:"voice,omitempty" json:"voice,omitempty"`
	Key     string `firestore:"key,omitempty" json:"key,omitempty"`
}

type Sheet struct {
	Instrument
	Id       string `firestore:"object_name" json:"file_id"`
	Title    string `firestore:"-" json:"title"`
	Band     string `firestore:"-" json:"band,omitempty"`
	FileName string `firestore:"file_name,omitempty" json:"file_name,omitempty"`
	Url      string `firestore:"-" json:"url,omitempty"`
}

type SheetGroup struct {
	Title       string    `firestore:"title,omitempty" json:"title"`
	Band        string    `firestore:"band,omitempty" json:"band,omitempty"`
	GroupKey    string    `firestore:"group_key,omitempty" json:"group_key,omitempty"`
	LastUpdated time.Time `firestore:"last_updated" json:"last_updated,omitempty"`
	ParentPath  string    `firestore:"parent_path,omitempty" json:"parent_path,omitempty"`
	Sheets      []Sheet   `firestore:"sheets" json:"sheets,omitempty"`
}

type SheetETag = string

func ToETag(lastUpdated time.Time, collectionSize int64) SheetETag {
	h := sha1.New()
	if collectionSize == 0 {
		return fmt.Sprintf("%x", h.Sum(nil))
	}
	hashValue := fmt.Sprintf("%v-%d", lastUpdated, collectionSize)
	h.Write([]byte(hashValue))
	return fmt.Sprintf("%x", h.Sum(nil))
}

type SheetConnector struct {
	Db             *FireDb
	CollectionName string
}

func (c *SheetConnector) SearchByGroupKeys(groupKeys []string, bandId string) ([]Sheet, error) {
	if len(groupKeys) == 0 {
		return []Sheet{}, nil
	}
	docs, err := c.Db.SearchByQuery("bands/"+bandId+"/"+c.CollectionName, GroupKeysQuery(groupKeys))
	if err != nil {
		return nil, err
	}
	groups, err := ParseDocuments[SheetGroup](docs)
	if err != nil {
		return nil, err
	}
	return FlattenSheets(groups), nil
}

func (c *SheetConnector) GetAllTitles(bandId string) ([]SheetGroup, error) {
	docs, err := c.Db.SearchByQuery("bands/"+bandId+"/"+c.CollectionName, GetTitles())
	if err != nil {
		return nil, err
	}
	return ParseDocuments[SheetGroup](docs)
}

func (c *SheetConnector) AddSheet(sheet *Sheet, bandId string) error {
	return c.Db.UpdateDocumentWithGroupKey("bands/"+bandId+"/"+c.CollectionName, GroupKey(sheet.Title), AddSheetFn(sheet))
}

func (c *SheetConnector) UpsertSheet(sheet *Sheet, bandId string) error {
	return c.Db.UpdateDocumentWithGroupKey("bands/"+bandId+"/"+c.CollectionName, GroupKey(sheet.Title), UpsertSheetFn(sheet))
}

func (c *SheetConnector) RemoveSheet(sheet *Sheet, bandId string) error {
	return c.Db.UpdateDocumentWithGroupKey("bands/"+bandId+"/"+c.CollectionName, GroupKey(sheet.Title), RemoveSheetFn(sheet))
}

func (c *SheetConnector) CountDocuments(bandId string) (int64, error) {
	return c.Db.CountDocuments("bands/" + bandId + "/" + c.CollectionName)
}

func (c *SheetConnector) GetLastUpdatedDocument(bandId string) (*SheetGroup, error) {
	doc, err := c.Db.SearchSingleDocument("bands/"+bandId+"/"+c.CollectionName, LastUpdatedQuery())
	if err != nil {
		return nil, err
	}
	sg, err := ParseDocument[SheetGroup](doc)
	if err != nil {
		return nil, err
	}
	return sg, nil
}

func (c *SheetConnector) GetEtag(bandId string) (string, error) {
	count, err := c.CountDocuments(bandId)
	if err != nil {
		return "", err
	}
	if count == 0 {
		return ToETag(time.Time{}, 0), nil
	}

	doc, err := c.GetLastUpdatedDocument(bandId)
	if err != nil {
		return "", err
	}
	if doc == nil {
		return "", fmt.Errorf("no documents found")
	}
	return ToETag(doc.LastUpdated, count), nil
}

func (sg *SheetGroup) AddSheetIfMissing(sheet *Sheet) {
	if sg == nil {
		return
	}
	for i := range sg.Sheets {
		if sg.Sheets[i].Id == sheet.Id {
			sg.Sheets[i] = *sheet
			return
		}
	}
	sg.Sheets = append(sg.Sheets, *sheet)
}

func GetTitles() DocQuery {
	return func(cr *firestore.CollectionRef) firestore.Query {
		return cr.SelectPaths(
			firestore.FieldPath{"title"},
			firestore.FieldPath{"band"},
			firestore.FieldPath{"group_key"},
			firestore.FieldPath{"last_updated"},
		)
	}
}

func AddSheetFn(sheet *Sheet) DocUpdateFn {
	return func(transaction *firestore.Transaction, ref *firestore.DocumentRef) error {
		err := transaction.Set(ref, map[string]interface{}{
			"sheets":       firestore.ArrayUnion(sheet),
			"title":        sheet.Title,
			"band":         sheet.Band,
			"group_key":    GroupKey(sheet.Title),
			"last_updated": time.Now().UTC(),
		}, firestore.MergeAll)
		return err
	}
}

func UpsertSheetFn(sheet *Sheet) DocUpdateFn {
	return func(transaction *firestore.Transaction, ref *firestore.DocumentRef) error {
		var sg SheetGroup
		if doc, err := transaction.Get(ref); err == nil {
			if err := doc.DataTo(&sg); err != nil {
				return err
			}
		}
		sg.AddSheetIfMissing(sheet)
		sg.Title = sheet.Title
		sg.Band = sheet.Band
		sg.GroupKey = GroupKey(sheet.Title)
		sg.LastUpdated = time.Now().UTC()
		return transaction.Set(ref, sg)
	}
}

func RemoveSheetFn(sheet *Sheet) DocUpdateFn {
	return func(transaction *firestore.Transaction, ref *firestore.DocumentRef) error {
		var sg SheetGroup
		doc, err := transaction.Get(ref)
		if err != nil {
			return err
		}
		if err := doc.DataTo(&sg); err != nil {
			return err
		}

		filtered := sg.Sheets[:0]
		for _, s := range sg.Sheets {
			if s.Id != sheet.Id {
				filtered = append(filtered, s)
			}
		}

		if len(filtered) == 0 {
			return transaction.Delete(ref)
		}

		sg.Sheets = filtered
		sg.LastUpdated = time.Now().UTC()
		return transaction.Set(ref, sg)
	}
}

func (sg *SheetGroup) GetSheets() []Sheet {
	var baseURL string
	if val, ok := os.LookupEnv(sheetStorageBaseURLEnv); ok {
		baseURL = strings.TrimRight(val, "/")
	} else {
		baseURL = DEFAULT_SHEET_STORAGE_BASE_URL
	}
	bucketName := strings.TrimSpace(os.Getenv(sheetStorageBucketEnv))
	for i := range sg.Sheets {
		sg.Sheets[i].Title = sg.Title
		sg.Sheets[i].Band = sg.Band
		if sg.Sheets[i].Id != "" && bucketName != "" {
			sg.Sheets[i].Url = baseURL + "/storage/v1/b/" + bucketName + "/o/" + url.PathEscape(sg.Sheets[i].Id) + "?alt=media"
		}
	}
	return sg.Sheets
}

func ToSheet(rawPath, instrumentName, instrumentNamePol, voice, key string) (*Sheet, error) {
	fileName := path.Base(rawPath)
	title := path.Base(path.Dir(rawPath))
	band := path.Base(path.Dir(path.Dir(rawPath)))
	if title == "." || title == "/" {
		title = ""
	}
	if band == "." || band == "/" {
		band = ""
	}

	id := rawPath

	instrument := Instrument{
		Name: instrumentName, NamePol: instrumentNamePol, Key: key, Voice: voice}
	return &Sheet{Instrument: instrument, Id: id, FileName: fileName, Title: title, Band: band}, nil
}

func ToSheetWithMatcher(rawPath string) (*Sheet, error) {
	fileName := path.Base(rawPath)
	title := path.Base(path.Dir(rawPath))
	band := path.Base(path.Dir(path.Dir(rawPath)))
	if title == "." || title == "/" {
		title = ""
	}
	if band == "." || band == "/" {
		band = ""
	}

	id := rawPath
	match, err := matcher.Analyze(fileName)
	if err != nil {
		return nil, err
	}
	return &Sheet{
		Instrument: Instrument{
			Name:    match.Instrument.NameEng,
			NamePol: match.Instrument.NamePol,
			Key:     match.Key,
			Voice:   match.GetVoice(),
		},
		Id:       id,
		FileName: fileName,
		Title:    title,
		Band:     band,
	}, nil
}

func NewSheetGroup(title string, sheet Sheet) *SheetGroup {
	return &SheetGroup{
		Title:       title,
		Band:        sheet.Band,
		GroupKey:    GroupKey(title),
		LastUpdated: time.Now().UTC(),
		Sheets:      []Sheet{sheet},
	}
}

func GroupKey(title string) string {
	normalizedTitle := normalizeGroupPart(title)
	if normalizedTitle == "" {
		return ""
	}
	return normalizedTitle
}

func normalizeGroupPart(value string) string {
	lowered := strings.ToLower(strings.TrimSpace(value))
	if lowered == "" {
		return ""
	}
	collapsed := strings.Join(strings.Fields(lowered), " ")
	slug := groupKeySeparatorRegex.ReplaceAllString(collapsed, "-")
	return strings.Trim(slug, "-")
}

func FlattenSheets(sheetGroups []SheetGroup) []Sheet {
	result := make([]Sheet, 0)
	for _, group := range sheetGroups {
		result = append(result, group.GetSheets()...)
	}
	return result
}

func CalculateEtag(sheetGroups []SheetGroup) string {
	if len(sheetGroups) == 0 {
		return ToETag(time.Time{}, 0)
	}
	lastUpdatedElement := slices.MaxFunc(sheetGroups, func(a SheetGroup, b SheetGroup) int {
		return a.LastUpdated.Compare(b.LastUpdated)
	})
	return ToETag(lastUpdatedElement.LastUpdated, int64(len(sheetGroups)))
}
