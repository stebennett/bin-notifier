package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stebennett/bin-notifier/pkg/config"
	"github.com/stebennett/bin-notifier/pkg/scraper"
	"github.com/stretchr/testify/assert"
)

// mockScraper is a mock implementation of BinScraper for testing
type mockScraper struct {
	binTimes []scraper.BinTime
	err      error
}

func (m *mockScraper) ScrapeBinTimes(postcode string, address string) ([]scraper.BinTime, error) {
	return m.binTimes, m.err
}

// mockSender records notification attempts.
type mockSender struct {
	calls []sendCall
	err   error
	errs  []error
}

type sendCall struct {
	body   string
	dryRun bool
}

func (m *mockSender) Send(body string, dryRun bool) error {
	m.calls = append(m.calls, sendCall{body: body, dryRun: dryRun})
	if len(m.calls) <= len(m.errs) {
		return m.errs[len(m.calls)-1]
	}
	return m.err
}

func newMockFactory(scrapers map[string]*mockScraper) ScraperFactory {
	return func(name string) (BinScraper, error) {
		s, ok := scrapers[name]
		if !ok {
			return nil, errors.New("unknown scraper: " + name)
		}
		return s, nil
	}
}

func createTestConfig() config.Config {
	return config.Config{
		Locations: []config.Location{
			{
				Label:       "Home",
				Scraper:     "bracknell",
				PostCode:    "RG12 1AB",
				AddressCode: "12345",
				CollectionDays: []config.CollectionDay{
					{
						Day:         time.Tuesday,
						Types:       []string{"General Waste", "Recycling"},
						EveryNWeeks: 1,
					},
				},
			},
		},
	}
}

func TestNotifier_SendsCombinedMessageWhenCollectionTomorrow(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
			{Type: "Recycling", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	r := results[0]
	assert.Nil(t, r.Error)
	assert.True(t, r.Sent)
	assert.Equal(t, 2, len(r.Collections))
	assert.Len(t, sender.calls, 1)
	assert.Equal(t, "Home: Tomorrows bin collections are: General Waste, Recycling", r.Message)
	assert.Equal(t, r.Message, sender.calls[0].body)
	assert.False(t, sender.calls[0].dryRun)
}

func TestNotifier_MessagePrefixedWithLabel(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Contains(t, results[0].Message, "Home:")
}

func TestNotifier_SendsWarningOnRegularDayNoCollections(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	nextWeek := time.Date(2024, 1, 22, 0, 0, 0, 0, time.UTC) // Monday +1 week

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: nextWeek},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	r := results[0]
	assert.Nil(t, r.Error)
	assert.True(t, r.Sent)
	assert.Equal(t, "Home: Expected General Waste, Recycling collection tomorrow (Tuesday) but none scheduled.", r.Message)
	assert.Equal(t, []sendCall{{body: r.Message, dryRun: false}}, sender.calls)
	assert.Equal(t, 0, len(r.Collections))
}

func TestNotifier_NoSendWhenNoCollectionsAndNotRegularDay(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	nextWeek := time.Date(2024, 1, 22, 0, 0, 0, 0, time.UTC) // Monday +1 week

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: nextWeek},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	cfg.Locations[0].CollectionDays = []config.CollectionDay{
		{Day: time.Wednesday, Types: []string{"General Waste"}, EveryNWeeks: 1},
	}
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	r := results[0]
	assert.Nil(t, r.Error)
	assert.False(t, r.Sent)
	assert.Empty(t, r.Message)
	assert.Equal(t, 0, len(r.Collections))
	assert.Len(t, sender.calls, 0)
}

func TestNotifier_ScraperErrorContinuesOtherLocations(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	failScr := &mockScraper{err: errors.New("scraper failed")}
	okScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "Recycling", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{
			"bracknell": failScr,
			"wokingham": okScr,
		}),
		Sender: sender,
		Clock:  func() time.Time { return today },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{Label: "Home", Scraper: "bracknell", PostCode: "RG12 1AB", AddressCode: "12345", CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"General Waste"}, EveryNWeeks: 1}}},
			{Label: "Office", Scraper: "wokingham", PostCode: "RG42 2XY", AddressCode: "67890", CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"General Waste"}, EveryNWeeks: 1}}},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 2)
	assert.NotNil(t, results[0].Error)
	assert.Contains(t, results[0].Error.Error(), "scraper failed")
	assert.Nil(t, results[1].Error)
	assert.True(t, results[1].Sent)
	assert.Len(t, sender.calls, 1)
}

func TestNotifier_SendErrorRecordedInResult(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{err: errors.New("send failed")}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.NotNil(t, results[0].Error)
	assert.ErrorContains(t, results[0].Error, "send failed")
	assert.ErrorContains(t, results[0].Error, "notification error")
	assert.False(t, results[0].Sent)
	assert.Equal(t, "Home: Tomorrows bin collections are: General Waste", sender.calls[0].body)
}

func TestNotifier_SendFailureContinuesOtherLocations(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC)
	sender := &mockSender{errs: []error{errors.New("first send failed"), nil}}
	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{
			"bracknell": {binTimes: []scraper.BinTime{{Type: "General Waste", CollectionTime: tomorrow}}},
			"wokingham": {binTimes: []scraper.BinTime{{Type: "Recycling", CollectionTime: tomorrow}}},
		}),
		Sender: sender,
		Clock:  func() time.Time { return today },
	}
	cfg := createTestConfig()
	cfg.Locations = append(cfg.Locations, config.Location{
		Label: "Office", Scraper: "wokingham", PostCode: "RG42 2XY", AddressCode: "67890",
		CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"Recycling"}, EveryNWeeks: 1}},
	})

	results := notifier.Run(cfg)
	if assert.Len(t, results, 2) {
		assert.ErrorContains(t, results[0].Error, "first send failed")
		assert.False(t, results[0].Sent)
		assert.NoError(t, results[1].Error)
		assert.True(t, results[1].Sent)
	}
	assert.Equal(t, []sendCall{
		{body: "Home: Tomorrows bin collections are: General Waste"},
		{body: "Office: Tomorrows bin collections are: Recycling"},
	}, sender.calls)
}

func TestNotifier_UsesTodayDateFromConfig(t *testing.T) {
	clock := func() time.Time { return time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC) }
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC)

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          clock,
	}

	cfg := createTestConfig()
	cfg.TodayDate = "2024-01-15"
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
	assert.True(t, results[0].Sent)
	assert.Contains(t, results[0].Message, "General Waste")
}

func TestNotifier_InvalidTodayDateReturnsError(t *testing.T) {
	mockScr := &mockScraper{binTimes: []scraper.BinTime{}}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return time.Now() },
	}

	cfg := createTestConfig()
	cfg.TodayDate = "invalid-date"
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.NotNil(t, results[0].Error)
	assert.Contains(t, results[0].Error.Error(), "invalid today date")
}

func TestNotifier_DryRunPassedToSender(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := createTestConfig()
	cfg.DryRun = true
	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
	assert.Len(t, sender.calls, 1)
	assert.True(t, sender.calls[0].dryRun)
	assert.True(t, results[0].Sent)
	assert.Equal(t, "Home: Tomorrows bin collections are: General Waste", sender.calls[0].body)
}

func TestNotifier_MultipleLocations(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	tomorrow := time.Date(2024, 1, 16, 0, 0, 0, 0, time.UTC) // Tuesday

	homeScraper := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: tomorrow},
		},
	}
	officeScraper := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "Recycling", CollectionTime: tomorrow},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{
			"bracknell": homeScraper,
			"wokingham": officeScraper,
		}),
		Sender: sender,
		Clock:  func() time.Time { return today },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{Label: "Home", Scraper: "bracknell", PostCode: "RG12 1AB", AddressCode: "12345", CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"General Waste"}, EveryNWeeks: 1}}},
			{Label: "Office", Scraper: "wokingham", PostCode: "RG42 2XY", AddressCode: "67890", CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"General Waste"}, EveryNWeeks: 1}}},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 2)
	assert.Nil(t, results[0].Error)
	assert.Nil(t, results[1].Error)
	assert.True(t, results[0].Sent)
	assert.True(t, results[1].Sent)
	assert.Len(t, sender.calls, 2)
	assert.Equal(t, "Home: Tomorrows bin collections are: General Waste", sender.calls[0].body)
	assert.Equal(t, "Office: Tomorrows bin collections are: Recycling", sender.calls[1].body)
}

func TestNotifier_UnknownScraperRecordsError(t *testing.T) {
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{}),
		Sender:         sender,
		Clock:          func() time.Time { return time.Now() },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{Label: "Home", Scraper: "unknown", PostCode: "RG12 1AB", AddressCode: "12345", CollectionDays: []config.CollectionDay{{Day: time.Tuesday, Types: []string{"General Waste"}, EveryNWeeks: 1}}},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.NotNil(t, results[0].Error)
	assert.Contains(t, results[0].Error.Error(), "scraper error")
}

func TestNotifier_FortnightlyOnWeekSendsWarning(t *testing.T) {
	today := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC) // Thursday
	// tomorrow is Friday 2026-01-16, exactly 2 weeks after reference date 2026-01-02 = on week

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{
				Label:       "Home",
				Scraper:     "bracknell",
				PostCode:    "RG12 1AB",
				AddressCode: "12345",
				CollectionDays: []config.CollectionDay{
					{
						Day:           time.Friday,
						Types:         []string{"Garden Waste"},
						EveryNWeeks:   2,
						ReferenceDate: "2026-01-02",
					},
				},
			},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
	assert.True(t, results[0].Sent)
	assert.Equal(t, "Home: Expected Garden Waste collection tomorrow (Friday) but none scheduled.", results[0].Message)
	assert.Equal(t, results[0].Message, sender.calls[0].body)
}

func TestNotifier_FortnightlyOffWeekNoMessage(t *testing.T) {
	today := time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC) // Thursday
	// tomorrow is Friday 2026-01-09, 1 week after reference date 2026-01-02 = off week for fortnightly

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{
				Label:       "Home",
				Scraper:     "bracknell",
				PostCode:    "RG12 1AB",
				AddressCode: "12345",
				CollectionDays: []config.CollectionDay{
					{
						Day:           time.Friday,
						Types:         []string{"Garden Waste"},
						EveryNWeeks:   2,
						ReferenceDate: "2026-01-02",
					},
				},
			},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
	assert.False(t, results[0].Sent)
	assert.Len(t, sender.calls, 0)
}

func TestNotifier_MultipleCollectionDaysWarnings(t *testing.T) {
	today := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)   // Monday
	nextWeek := time.Date(2024, 1, 22, 0, 0, 0, 0, time.UTC) // Monday +1 week

	mockScr := &mockScraper{
		binTimes: []scraper.BinTime{
			{Type: "General Waste", CollectionTime: nextWeek},
		},
	}
	sender := &mockSender{}

	notifier := &Notifier{
		ScraperFactory: newMockFactory(map[string]*mockScraper{"bracknell": mockScr}),
		Sender:         sender,
		Clock:          func() time.Time { return today },
	}

	cfg := config.Config{
		Locations: []config.Location{
			{
				Label:       "Home",
				Scraper:     "bracknell",
				PostCode:    "RG12 1AB",
				AddressCode: "12345",
				CollectionDays: []config.CollectionDay{
					{Day: time.Tuesday, Types: []string{"Recycling"}, EveryNWeeks: 1},
					{Day: time.Tuesday, Types: []string{"Food Waste"}, EveryNWeeks: 1},
				},
			},
		},
	}

	results := notifier.Run(cfg)

	assert.Len(t, results, 1)
	assert.Nil(t, results[0].Error)
	assert.True(t, results[0].Sent)
	assert.Len(t, sender.calls, 2)
	first := "Home: Expected Recycling collection tomorrow (Tuesday) but none scheduled."
	second := "Home: Expected Food Waste collection tomorrow (Tuesday) but none scheduled."
	assert.Equal(t, []sendCall{{body: first}, {body: second}}, sender.calls)
	assert.Equal(t, first+"; "+second, results[0].Message)
}
