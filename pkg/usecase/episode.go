package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/entity"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/errcode"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/external"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/repository"
	"github.com/aws/aws-xray-sdk-go/xray"
	"golang.org/x/sync/errgroup"
)

type ListEpisodesRequest struct {
	Limit    int
	Offset   int
	SeasonID string
	SeriesID string
}

type ListEpisodesResponse struct {
	Episodes entity.Episodes
	Series   entity.SeriesMulti
	Seasons  entity.Seasons
}

func (u *UsecaseImpl) ListEpisodes(ctx context.Context, req *ListEpisodesRequest) (*ListEpisodesResponse, error) {
	ctx, seg := xray.BeginSubsegment(ctx, "usecase.UsecaseImpl#ListEpisodes")
	defer seg.Close(nil)

	params := &repository.ListEpisodesParams{
		Limit:    req.Limit,
		Offset:   req.Offset,
		SeasonID: req.SeasonID,
	}

	key := fmt.Sprintf("%v", req)
	resp := &ListEpisodesResponse{}
	hit, err := u.valkey.Get(ctx, key, resp)
	if err != nil {
		// キャッシュ取得に失敗した場合は、キャッシュを使わずにDBから取得する
		fmt.Println("valkey.Get failed:", err)
	}
	if hit {
		// ヒットしても閲覧履歴の送信は行う
		go func() {
			_ = u.external.SendViewEvents(context.WithoutCancel(ctx), resp.Episodes.IDs())
		}()
		return resp, nil
	}

	episodes, err := u.db.Episode.List(ctx, params)
	if err != nil {
		return nil, errcode.New(err)
	}

	// 外部APIへのreqを非同期で投げる
	episodeIDs := episodes.IDs()
	var g errgroup.Group
	var ads []external.Ad
	var views []external.View
	var recs []external.Recommendation
	g.Go(func() error {
		var err error
		ads, err = u.external.ListAds(ctx, episodeIDs)
		return err
	})
	g.Go(func() error {
		var err error
		views, err = u.external.ListViews(ctx, episodeIDs)
		return err
	})
	g.Go(func() error {
		var err error
		recs, err = u.external.ListRecommendations(ctx, episodeIDs)
		return err
	})

	go func() {
		_ = u.external.SendViewEvents(context.WithoutCancel(ctx), episodeIDs)
	}()

	// Fetch series and seasons while the external requests are in flight.
	seriesIDs := episodes.IDs()
	series, err := u.db.Series.BatchGet(ctx, seriesIDs)
	if err != nil {
		return nil, errcode.New(err)
	}

	seasonIDs := make([]string, 0, len(episodes))
	for i := range episodes {
		if episodes[i].SeasonID == nil {
			continue
		}
		l := *episodes[i].SeasonID
		seasonIDs = append(seasonIDs, l)
	}
	seasons, err := u.db.Season.BatchGet(ctx, seasonIDs)
	if err != nil {
		return nil, errcode.New(err)
	}

	// 外部APIのresを待つ
	if err := g.Wait(); err != nil {
		return nil, errcode.New(err)
	}
	external.MergeIntoEpisodes(episodes, ads, views, recs)

	resp = &ListEpisodesResponse{
		Episodes: episodes,
		Series:   series,
		Seasons:  seasons,
	}
	sanitizeListEpisodes(resp)

	// キャッシュに保存する
	u.valkey.Set(ctx, key, resp, time.Second*10)
	return resp, nil
}
