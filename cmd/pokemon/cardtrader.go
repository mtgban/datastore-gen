package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mtgban/datastore-gen/internal/emit"
)

const (
	cardtraderAPI  = "https://api.cardtrader.com/api/v2/"
	cardtraderSite = "https://www.cardtrader.com"

	// cardtraderGame is Card Trader's id for Pokemon.
	cardtraderGame = 5

	// cardtraderToken names the variable holding the API token.
	cardtraderToken = "CARDTRADER_TOKEN_BEARER"

	// cardtraderWorkers is how many expansions are read at once, and
	// cardtraderPause the wait between two requests: Card Trader answers 429
	// past some 200 in ten seconds, and the scrapers ask it too.
	cardtraderWorkers = 8
	cardtraderPause   = 100 * time.Millisecond

	// cardtraderUploads is the path a real picture sits under. A card with
	// none is given a stand-in from elsewhere, on 963 of 76,764 blueprints.
	cardtraderUploads = "/uploads/blueprints/"
)

// cardtraderBlueprint is one card as Card Trader lists it, down to what
// joins its picture to a TCGplayer product.
type cardtraderBlueprint struct {
	ID          int `json:"id"`
	TCGplayerID int `json:"tcg_player_id"`
	Image       struct {
		Show struct {
			URL string `json:"url"`
		} `json:"show"`
	} `json:"image"`
}

// loadCardtraderImages reads Card Trader's picture of each TCGplayer
// product, by product id, from a file when a path is given, or from the API
// behind the last-good cache.
func loadCardtraderImages(path, cacheDir string) (map[int]string, error) {
	var data []byte
	var err error
	if path != "" {
		data, err = os.ReadFile(path)
	} else {
		data, err = emit.Upstream{
			Source:    "Card Trader",
			Check:     emit.Reads(func(images map[int]string) int { return len(images) }),
			CacheDir:  cacheDir,
			CacheName: "cardtrader-images.json",
		}.Cached(fetchCardtraderImages)
	}
	if err != nil {
		return nil, err
	}
	var images map[int]string
	err = json.Unmarshal(data, &images)
	if err != nil {
		return nil, err
	}
	return images, nil
}

// fetchCardtraderImages walks every Pokemon expansion's blueprints. One that
// does not answer fails the whole read, so the cache is never replaced by a
// partial list.
func fetchCardtraderImages() ([]byte, error) {
	token := os.Getenv(cardtraderToken)
	if token == "" {
		return nil, errors.New("no " + cardtraderToken)
	}
	api := emit.Upstream{Source: "Card Trader", Bearer: token}

	data, err := api.Fetch(cardtraderAPI + "expansions")
	if err != nil {
		return nil, err
	}
	var expansions []struct {
		ID     int `json:"id"`
		GameID int `json:"game_id"`
	}
	err = json.Unmarshal(data, &expansions)
	if err != nil {
		return nil, err
	}

	var mu sync.Mutex
	var blueprints []cardtraderBlueprint
	var failed error
	ids := make(chan int)
	var wg sync.WaitGroup
	for range cardtraderWorkers {
		wg.Go(func() {
			for id := range ids {
				listed, err := cardtraderExpansion(api, id)
				mu.Lock()
				blueprints = append(blueprints, listed...)
				failed = cmp.Or(failed, err)
				mu.Unlock()
			}
		})
	}
	for _, expansion := range expansions {
		mu.Lock()
		stop := failed != nil
		mu.Unlock()
		if stop {
			break
		}
		if expansion.GameID == cardtraderGame {
			ids <- expansion.ID
			time.Sleep(cardtraderPause)
		}
	}
	close(ids)
	wg.Wait()
	if failed != nil {
		return nil, failed
	}
	return json.Marshal(cardtraderPictures(blueprints))
}

func cardtraderExpansion(api emit.Upstream, id int) ([]cardtraderBlueprint, error) {
	data, err := api.Fetch(fmt.Sprintf("%sblueprints/export?expansion_id=%d", cardtraderAPI, id))
	if err != nil {
		return nil, err
	}
	var listed []cardtraderBlueprint
	err = json.Unmarshal(data, &listed)
	return listed, err
}

// cardtraderPictures keys the real pictures by TCGplayer product id, the
// oldest blueprint winning where two name one product.
func cardtraderPictures(blueprints []cardtraderBlueprint) map[int]string {
	slices.SortFunc(blueprints, func(a, b cardtraderBlueprint) int { return cmp.Compare(a.ID, b.ID) })
	images := map[int]string{}
	for _, blueprint := range blueprints {
		url := blueprint.Image.Show.URL
		if blueprint.TCGplayerID == 0 || !strings.HasPrefix(url, cardtraderUploads) {
			continue
		}
		_, found := images[blueprint.TCGplayerID]
		if !found {
			images[blueprint.TCGplayerID] = cardtraderSite + url
		}
	}
	return images
}
