# Portfolio Module Methodology

The shared methodology index, numeric conventions and roadmap boundary are documented in [`docs/methodology.md`](../../docs/methodology.md); validation evidence is summarized in [`docs/validation.md`](../../docs/validation.md).

Bu belge `internal/portfolio` paketindeki değerleme, ağırlık kontrolü, birleştirme ve yeniden dengeleme (rebalancing) kurallarını tanımlar (`MAIN.md` §10).

## 1. Ağırlık ve Pay Gösterimleri (`portfolio.go`)

- **Ağırlık bazlı (`BuildFromWeights`):** Ağırlıklar alfabetik sıralı ticker düzeninde doğrulanır. Sessiz normalizasyon yapılmaz: `|sum(w) - 1| > WeightTolerance` (varsayılan `1e-6`) ise `ErrWeightSum` döner. Normalizasyon yalnızca `NormalizeWeights: true` verildiğinde uygulanır ve `WEIGHTS_NORMALIZED` uyarısı üretilir.
- **Pay bazlı (`ValueFromShares`):** Her pozisyon değerleme tarihindeki fiyatıyla kendi para biriminde değerlenir; baz paradan farklı her para birimi için `fxRates[currency]` zorunludur (`1 foreign = fxRate base`, eksikse `ErrMissingFX`). Eksik, sıfır veya negatif fiyatlar (ör. delist) `ErrMissingPrice` / `ErrInvalidPrice` döndürür.

## 2. Getiri Birleştirme ve Varyans

- Pozisyon getiri serileri `risk.AlignReturnSeries` ile ortak tarihlerde (inner join) hizalanır ve `Provenance` içinde `Tickers`, `Weights`, tarih aralığı ve `MissingPolicy` kaydedilir.
- Portföy getirisi: $r_{p,t} = \sum_i w_i r_{i,t}$ (simple getiri için tam, log getiri için yaklaşık olup `LOG_RETURN_WEIGHTED_APPROX` uyarısı üretilir).
- Portföy varyansı: $\sigma_p^2 = w^\top \Sigma w$ (`linalg.QuadraticForm`), yıllık volatilite $\sigma_p \sqrt{\text{tradingDays}}$.

## 3. İşlem Maliyetli Rebalance Simülasyonu (`rebalance.go`)

- Her gün `t` sonunda varlık getirileri uygulanır ve pozisyon ağırlıkları doğal olarak kayar (drift).
- `t ∈ RebalanceDates` ise gün sonunda hedef ağırlıklara dönülür:
  - **Tek yönlü turnover:** $\text{TO}_t = \frac{1}{2} \sum_i |w_i^{\text{target}} - w_i^{\text{before}}|$
  - **İşlem maliyeti:** $\text{Cost}_t = V_t^{\text{before}} \cdot \left(\sum_i |w_i^{\text{target}} - w_i^{\text{before}}|\right) \cdot \frac{\text{bps}}{10000}$
  - Maliyet hemen özsermayeden düşülür ve kalan tutar `targetWeights` oranında dağıtılır.
