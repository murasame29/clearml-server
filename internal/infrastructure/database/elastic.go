package database

import (
	"fmt"

	elasticsearch "github.com/elastic/go-elasticsearch/v8"
)

func NewElastic(addresses ...string) (*elasticsearch.Client, error) {
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: addresses})
	if err != nil {
		return nil, fmt.Errorf("create elasticsearch client: %w", err)
	}
	return client, nil
}
