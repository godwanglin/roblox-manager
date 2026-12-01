package robloxweb

import (
	"context"
	"fmt"
)

// GameStats is the public player count of a universe (games.roblox.com, no auth).
type GameStats struct {
	ID          int64  `json:"id"`
	RootPlaceID int64  `json:"rootPlaceId"`
	Name        string `json:"name"`
	Playing     int    `json:"playing"`
	MaxPlayers  int    `json:"maxPlayers"`
	Visits      int64  `json:"visits"`
}

func (c *Client) Game(ctx context.Context, universeID string) (*GameStats, error) {
	var out struct {
		Data []GameStats `json:"data"`
	}
	if err := c.getJSON(ctx, "GET", "https://games.roblox.com/v1/games?universeIds="+universeID, nil, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("universe %s not found", universeID)
	}
	return &out.Data[0], nil
}

// PublicServerCount counts the public servers of a place (games.roblox.com, no auth, first 100).
// Private (VIP) servers are not included.
func (c *Client) PublicServerCount(ctx context.Context, placeID int64) (int, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, "GET", fmt.Sprintf("https://games.roblox.com/v1/games/%d/servers/Public?limit=100", placeID), nil, &out); err != nil {
		return 0, err
	}
	return len(out.Data), nil
}
