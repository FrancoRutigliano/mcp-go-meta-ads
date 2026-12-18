package postgres

import (
	"reflect"
	"testing"

	"github.com/mashats/meta-ads-manager/internal/domain/mailcampaign"
)

func TestVersionsRoundTripKeepTheImage(t *testing.T) {
	in := []mailcampaign.Version{
		{Label: "A", Subject: "Verano", ImageKey: "uploads/a.jpg", ImageAlt: "Capelinas", SendHour: 10, ProductIDs: []int64{}},
		{Label: "B", Subject: "Verano", Body: "Hola", SendHour: 10, ProductIDs: []int64{7}},
	}
	raw, err := encodeVersions(in)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	out, err := decodeVersions(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("ida y vuelta:\n%+v\n%+v", in, out)
	}
}

func TestVersionsWithoutImageReadFromOldRows(t *testing.T) {
	out, err := decodeVersions([]byte(`[{"label":"A","subject":"s","body":"b","product_ids":[1],"offer":{},"send_hour":9}]`))
	if err != nil || out[0].HasImage() || out[0].ImageAlt != "" {
		t.Fatalf("out %+v, err %v", out, err)
	}
}
