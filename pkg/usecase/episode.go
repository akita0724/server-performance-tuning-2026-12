package usecase

import (
	"context"

	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/entity"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/errcode"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/external"
	"github.com/CyberAgentHack/server-performance-tuning-2026-12/pkg/repository"
	"github.com/aws/aws-xray-sdk-go/xray"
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

type asyncResult[T any] struct {
	value T
	err   error
}

// 非同期で呼び出すためのヘルパー関数
func asyncCall[T any](call func(context.Context, []string) (T, error), ctx context.Context, ids []string) <-chan asyncResult[T] {
	result := make(chan asyncResult[T], 1)
	go func() {
		value, err := call(ctx, ids)
		result <- asyncResult[T]{value: value, err: err}
	}()
	return result
}

func (u *UsecaseImpl) ListEpisodes(ctx context.Context, req *ListEpisodesRequest) (*ListEpisodesResponse, error) {
	ctx, seg := xray.BeginSubsegment(ctx, "usecase.UsecaseImpl#ListEpisodes")
	defer seg.Close(nil)

	params := &repository.ListEpisodesParams{
		Limit:    req.Limit,
		Offset:   req.Offset,
		SeasonID: req.SeasonID,
	}
	episodes, err := u.db.Episode.List(ctx, params)
	if err != nil {
		return nil, errcode.New(err)
	}

	// 外部APIへのreqを非同期で投げる
	episodeIDs := episodes.IDs()
	adsCh := asyncCall(u.external.ListAds, ctx, episodeIDs)
	viewsCh := asyncCall(u.external.ListViews, ctx, episodeIDs)
	recsCh := asyncCall(u.external.ListRecommendations, ctx, episodeIDs)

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
	ads := <-adsCh
	if ads.err != nil {
		return nil, errcode.New(ads.err)
	}
	views := <-viewsCh
	if views.err != nil {
		return nil, errcode.New(views.err)
	}
	recs := <-recsCh
	if recs.err != nil {
		return nil, errcode.New(recs.err)
	}
	external.MergeIntoEpisodes(episodes, ads.value, views.value, recs.value)

	_ = u.external.SendViewEvents(ctx, episodeIDs)

	resp := &ListEpisodesResponse{
		Episodes: episodes,
		Series:   series,
		Seasons:  seasons,
	}
	sanitizeListEpisodes(resp)
	return resp, nil
}
