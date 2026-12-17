BINARY := hush
OUT_DIR := out

.PHONY: build test bench vet render-samples clean

build:
	go build -o $(BINARY) ./cmd/hush

test:
	go test -race -count=1 ./...

bench:
	go test -bench=Mixer -benchmem -run=^$$ ./internal/dsp

vet:
	go vet ./...

render-samples: build
	mkdir -p $(OUT_DIR)
	./$(BINARY) render --preset "Deep Work" --seconds 30 $(OUT_DIR)/preset-deep-work.wav
	./$(BINARY) render --preset "Rainy Night" --seconds 30 $(OUT_DIR)/preset-rainy-night.wav
	./$(BINARY) render --preset "Cabin Fire" --seconds 30 $(OUT_DIR)/preset-cabin-fire.wav
	./$(BINARY) render --preset "Midnight Drone" --seconds 30 $(OUT_DIR)/preset-midnight-drone.wav
	./$(BINARY) render --preset "Ocean" --seconds 30 $(OUT_DIR)/preset-ocean.wav
	./$(BINARY) render --preset "Stormwatch" --seconds 30 $(OUT_DIR)/preset-stormwatch.wav
	./$(BINARY) render --preset "Porch Light" --seconds 30 $(OUT_DIR)/preset-porch-light.wav
	./$(BINARY) render --preset "Side B" --seconds 30 $(OUT_DIR)/preset-side-b.wav
	./$(BINARY) render --preset "Last Ferry" --seconds 30 $(OUT_DIR)/preset-last-ferry.wav
	for ch in brown pink rain wind waves drone fire thunder vinyl crickets; do \
		./$(BINARY) render --channel $$ch --seconds 30 $(OUT_DIR)/channel-$$ch.wav; \
	done

clean:
	rm -rf $(BINARY) $(OUT_DIR)
