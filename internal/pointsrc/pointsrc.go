// Package pointsrc caches each guild's point sources (utils/pointSources.ts).
package pointsrc

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/disgoorg/disgo/discord"

	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Cache keeps point sources for the bot's lifetime, like the TS bot.
type Cache struct {
	api *tectonic.Client

	mu      sync.Mutex
	byGuild map[string][]tectonic.PointSource
}

func New(api *tectonic.Client) *Cache {
	return &Cache{api: api, byGuild: map[string][]tectonic.PointSource{}}
}

func (c *Cache) List(ctx context.Context, guildID string) ([]tectonic.PointSource, error) {
	c.mu.Lock()
	s, ok := c.byGuild[guildID]
	c.mu.Unlock()
	if ok {
		return s, nil
	}

	s, err := c.api.GetGuildPointSources(ctx, guildID)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.byGuild[guildID] = s
	c.mu.Unlock()
	return s, nil
}

// Resolved is a point source and the points it gives.
type Resolved struct {
	Source string
	Name   string
	Points int
}

// Resolve looks up a source. Unlike the TS getPoints, a failed lookup is an
// error, never a silent 0 (#155).
func (c *Cache) Resolve(ctx context.Context, guildID, source string) (Resolved, error) {
	sources, err := c.List(ctx, guildID)
	if err != nil {
		return Resolved{}, err
	}
	for _, s := range sources {
		if s.Source == source {
			return Resolved{Source: s.Source, Name: s.Name, Points: s.Points}, nil
		}
	}
	return Resolved{}, &tectonic.APIError{Status: 404, Code: tectonic.CodePointSourceNotFound, Message: fmt.Sprintf("Point source %s not found", source)}
}

// Choices returns up to 25 autocomplete choices matching typed.
func (c *Cache) Choices(ctx context.Context, guildID, typed string) ([]discord.AutocompleteChoice, error) {
	sources, err := c.List(ctx, guildID)
	if err != nil {
		return nil, err
	}
	typed = strings.ToLower(typed)
	choices := make([]discord.AutocompleteChoice, 0, 25)
	for _, s := range sources {
		name := fmt.Sprintf("%s | %d points", s.Name, s.Points)
		if typed != "" && !strings.Contains(strings.ToLower(name), typed) {
			continue
		}
		choices = append(choices, discord.AutocompleteChoiceString{Name: name, Value: s.Source})
		if len(choices) == 25 {
			break
		}
	}
	return choices, nil
}

// Name is a source's display name, falling back to the source itself when it
// can't be looked up: for rendering, where a failed lookup mustn't fail.
func (c *Cache) Name(ctx context.Context, guildID, source string) string {
	if r, err := c.Resolve(ctx, guildID, source); err == nil && r.Name != "" {
		return r.Name
	}
	return source
}
