package app

import (
	"encoding/json"
	"testing"
)

func TestEgressServiceParsers(t *testing.T) {
	decode := func(s string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	cases := []struct {
		name  string
		parse func(map[string]any) egressIPInfo
		raw   string
		want  egressIPInfo
	}{
		{
			name:  "ipapi.co",
			parse: parseIPAPICo,
			raw:   `{"ip":"198.51.100.1","country_name":"Japan","country_code":"JP","region":"Tokyo","city":"Tokyo","org":"Example Org","asn":"AS13335 Cloudflare","timezone":"Asia/Tokyo"}`,
			want:  egressIPInfo{IP: "198.51.100.1", Country: "Japan", CountryCode: "JP", Region: "Tokyo", City: "Tokyo", ISP: "Example Org", ASN: "AS13335 Example Org", Timezone: "Asia/Tokyo"},
		},
		{
			name:  "ipapi.is",
			parse: parseIPAPIIS,
			raw:   `{"ip":"198.51.100.2","location":{"country":"Japan","country_code":"JP","state":"Tokyo","city":"Tokyo","timezone":"Asia/Tokyo"},"asn":{"asn":64500,"org":"Example Net"},"company":{"name":"Example Co"}}`,
			want:  egressIPInfo{IP: "198.51.100.2", Country: "Japan", CountryCode: "JP", Region: "Tokyo", City: "Tokyo", ISP: "Example Net", ASN: "AS64500 Example Net", Timezone: "Asia/Tokyo"},
		},
		{
			name:  "ipwho.is",
			parse: parseIPWhoIs,
			raw:   `{"ip":"198.51.100.3","country":"Japan","country_code":"JP","region":"Tokyo","city":"Tokyo","connection":{"asn":64501,"org":"Who Org","isp":"Who ISP"},"timezone":{"id":"Asia/Tokyo"}}`,
			want:  egressIPInfo{IP: "198.51.100.3", Country: "Japan", CountryCode: "JP", Region: "Tokyo", City: "Tokyo", ISP: "Who Org", ASN: "AS64501 Who ISP", Timezone: "Asia/Tokyo"},
		},
		{
			name:  "skk",
			parse: parseSKK,
			raw:   `{"ip":"198.51.100.4","country":"JP","region":"Tokyo","city":"Tokyo","asn":64502,"asOrg":"SKK Org","timezone":"Asia/Tokyo"}`,
			want:  egressIPInfo{IP: "198.51.100.4", Country: "JP", CountryCode: "JP", Region: "Tokyo", City: "Tokyo", ISP: "SKK Org", ASN: "AS64502 SKK Org", Timezone: "Asia/Tokyo"},
		},
		{
			name:  "geojs",
			parse: parseGeoJS,
			raw:   `{"ip":"198.51.100.5","country":"Japan","country_code":"JP","region":"Tokyo","city":"Tokyo","organization_name":"Geo Org","asn":64503,"timezone":"Asia/Tokyo"}`,
			want:  egressIPInfo{IP: "198.51.100.5", Country: "Japan", CountryCode: "JP", Region: "Tokyo", City: "Tokyo", ISP: "Geo Org", ASN: "AS64503 Geo Org", Timezone: "Asia/Tokyo"},
		},
	}
	for _, tc := range cases {
		got := tc.parse(decode(tc.raw))
		if got != tc.want {
			t.Errorf("%s 解析结果不正确：\n got  %+v\n want %+v", tc.name, got, tc.want)
		}
	}
}

func TestEgressIPServiceListMatchesClashVerge(t *testing.T) {
	urls := map[string]bool{}
	for _, svc := range egressIPServices {
		urls[svc.URL] = true
	}
	for _, u := range []string{
		"https://api.ip.sb/geoip",
		"https://ipapi.co/json",
		"https://api.ipapi.is/",
		"https://ipwho.is/",
		"https://ip.api.skk.moe/cf-geoip",
		"https://get.geojs.io/v1/ip/geo.json",
	} {
		if !urls[u] {
			t.Errorf("缺少检测服务：%s", u)
		}
	}
}
