package kafka

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestTenantConsumer(t *testing.T) {
	c, err := New([]string{"localhost:9092"}, kgo.ClientID("inherited"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const topic = "ingestra.actions.outbound"
	if c.Topic(topic) != topic || !c.Accepts("other") {
		t.Fatal("platform defaults")
	}
	c.Prefix, c.ProjectID = "ingestra.customer.", "p"
	if c.Topic("external") != "external" || c.Topic("ingestra.raw.7d") != "ingestra.customer.raw.7d" {
		t.Fatal("topic replacement")
	}
	topics := []string{topic}
	consumer, err := c.Consumer("worker", topics)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	if topics[0] != topic || consumer.Topic(topic) != "ingestra.customer.actions.outbound" ||
		!consumer.Accepts("p") || consumer.Accepts("other") || consumer.Accepts("") {
		t.Fatal("tenant routing")
	}
	if consumer.Client.OptValue(kgo.ClientID) != "inherited" || consumer.Client.OptValue(kgo.ConsumerGroup) != "worker.ingestra.customer.p" {
		t.Fatal("lost client options or group scope")
	}
}
