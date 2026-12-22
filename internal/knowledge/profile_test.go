package knowledge

import "testing"

func sample() *BusinessProfile {
	return &BusinessProfile{
		Name: "Bloom Café",
		Services: []Service{
			{Name: "Cappuccino", Price: &Money{Amount: "4.50", Currency: "USD"}, Aliases: []string{"cap"}},
			{Name: "Catering", Price: nil},
		},
		Policies: []Policy{{Topic: "refund", Text: "Full refund within 30 days."}},
		Contacts: []Contact{
			{Kind: "email", Value: "hi@bloom.example"},
			{Kind: "escalation", Value: "manager@bloom.example"},
		},
	}
}

func TestFindService(t *testing.T) {
	p := sample()
	if s := p.FindService("Cappuccino"); s == nil || s.Name != "Cappuccino" {
		t.Fatalf("exact match failed: %+v", s)
	}
	if s := p.FindService("cap"); s == nil || s.Name != "Cappuccino" {
		t.Fatalf("alias match failed: %+v", s)
	}
	if s := p.FindService("how much is a cappuccino"); s == nil || s.Name != "Cappuccino" {
		t.Fatalf("substring match failed: %+v", s)
	}
	if s := p.FindService("espresso martini"); s != nil {
		t.Fatalf("expected no match, got %+v", s)
	}
}

func TestPriceOf(t *testing.T) {
	p := sample()
	if svc, ok := p.PriceOf("cappuccino"); !ok || svc.Price.String() != "USD 4.50" {
		t.Fatalf("cappuccino price lookup failed: ok=%v svc=%+v", ok, svc)
	}
	// Catering has no listed price → must report not-found so the officer defers.
	if _, ok := p.PriceOf("catering"); ok {
		t.Fatal("catering has no price; PriceOf must return false")
	}
	if _, ok := p.PriceOf("unicorn"); ok {
		t.Fatal("unknown service must return false")
	}
}

func TestPolicyOn(t *testing.T) {
	p := sample()
	if pol := p.PolicyOn("refund"); pol == nil || pol.Text == "" {
		t.Fatalf("refund policy lookup failed: %+v", pol)
	}
	if pol := p.PolicyOn("nonexistent"); pol != nil {
		t.Fatalf("expected nil policy, got %+v", pol)
	}
}

func TestEscalationContactPrefersEscalationKind(t *testing.T) {
	p := sample()
	if got := p.EscalationContact(); got != "manager@bloom.example" {
		t.Fatalf("escalation contact = %q, want manager@bloom.example", got)
	}
}

func TestFindServiceMatchesWholeWords(t *testing.T) {
	p := sample()
	p.Services = append(p.Services, Service{Name: "Sandwich", Aliases: []string{"Toasted roll"}})
	for query, want := range map[string]string{
		"What does the cape cost?":                    "",
		"How much is it for a capacity of 50 people?": "",
		"How much are capes?":                         "",
		"How much for two cappuccinos?":               "Cappuccino",
		"A cap, please: how much?":                    "Cappuccino",
		"Price of your sandwiches?":                   "Sandwich",
		"price of a toasted roll":                     "Sandwich",
		"price of a roll that is toasted":             "",
	} {
		got := ""
		if s := p.FindService(query); s != nil {
			got = s.Name
		}
		if got != want {
			t.Errorf("FindService(%q) = %q, want %q", query, got, want)
		}
	}
}

func TestFindServiceTakesTheLongestName(t *testing.T) {
	p := &BusinessProfile{Services: []Service{
		{Name: "Coffee"},
		{Name: "Iced Coffee"},
		{Name: "Pastry"},
	}}
	for query, want := range map[string]string{
		"How much is an iced coffee?":  "Iced Coffee",
		"two iced coffees, what cost?": "Iced Coffee",
		"How much is a coffee?":        "Coffee",
		"How much are your pastries?":  "Pastry",
	} {
		if got := p.FindService(query); got == nil || got.Name != want {
			t.Errorf("FindService(%q) = %v, want %s", query, got, want)
		}
	}
}
