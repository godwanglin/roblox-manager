package robloxweb

import (
	"context"
	"fmt"
	"net/http"
)

type GroupRole struct {
	Member    bool   `json:"member"`
	GroupID   int64  `json:"groupId"`
	GroupName string `json:"groupName,omitempty"`
	Role      string `json:"role,omitempty"`
	Rank      int    `json:"rank,omitempty"`
}

// GroupRoleOf reports whether userID has joined the community groupID (public API, no auth).
func (c *Client) GroupRoleOf(ctx context.Context, userID, groupID int64) (*GroupRole, error) {
	var res struct {
		Data []struct {
			Group struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"group"`
			Role struct {
				Name string `json:"name"`
				Rank int    `json:"rank"`
			} `json:"role"`
		} `json:"data"`
	}
	u := fmt.Sprintf("https://groups.roblox.com/v2/users/%d/groups/roles?includeLocked=true", userID)
	if err := c.getJSON(ctx, http.MethodGet, u, nil, &res); err != nil {
		return nil, err
	}
	out := &GroupRole{GroupID: groupID}
	for _, d := range res.Data {
		if d.Group.ID == groupID {
			out.Member, out.GroupName, out.Role, out.Rank = true, d.Group.Name, d.Role.Name, d.Role.Rank
			break
		}
	}
	return out, nil
}

// GroupName returns the community's name (for the settings card).
func (c *Client) GroupName(ctx context.Context, groupID int64) (string, error) {
	var res struct {
		Name string `json:"name"`
	}
	if err := c.getJSON(ctx, http.MethodGet, fmt.Sprintf("https://groups.roblox.com/v1/groups/%d", groupID), nil, &res); err != nil {
		return "", err
	}
	return res.Name, nil
}
