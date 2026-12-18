# Risk Engine Methodology — Returns, Volatility, Beta & Covariance

The shared methodology index, numeric conventions and roadmap boundary are documented in [`docs/methodology.md`](../../docs/methodology.md); validation evidence is summarized in [`docs/validation.md`](../../docs/validation.md).

Bu belge `internal/risk` paketindeki istatistiksel tanımları, varsayımları ve sınır durum davranışlarını açıklar (`MAIN.md` §9.1–§9.3).

## 1. Getiriler ve Tarih Hizalama (`returns.go`)

- **Simple return:** $r_t = \dfrac{P_t}{P_{t-1}} - 1$
- **Log return:** $r_t = \ln\!\left(\dfrac{P_t}{P_{t-1}}\right)$
- Varsayılan olarak `AdjClose` kullanılır; ham kapanış için `WithUseAdjClose(false)` verilebilir.
- Giriş serisi `fin.NewPriceSeries` ile artan tarihe sıralanır ve mükerrer tarihler reddedilir. Pozitif olmayan veya sonlu olmayan fiyatlar sessizce değiştirilmeden `ErrInvalidPrice` döndürülür.
- **Horizon aggregation:** Çakışmayan `horizon` uzunluklu bloklarda simple getiriler $\prod (1+r_i) - 1$, log getiriler $\sum r_i$ ile birleştirilir. Blok tarihi son gözlemin tarihidir; artakalan eksik blok atılır ve `RETURN_AGG_TRAILING_DROPPED` uyarısı üretilir.
- **Çoklu seri hizalama:**
  - `AlignInner`: yalnız tüm serilerde ortak olan tarihler tutulur.
  - `AlignForwardFill`: en geç başlayan serinin ilk tarihinden itibaren tarih birleşimi kullanılır (listelenme öncesi yapay fiyat üretilmez). Taşınan her fiyat `FillRecords` içine kaydedilir ve `PRICE_FORWARD_FILLED` uyarısı üretilir.

## 2. Volatilite Tahminleyicileri (`volatility.go`)

- **Historical:** `stats.SampleStdDev` (`n - 1` böleni) × $\sqrt{\text{tradingDays}}$. Varsayılan `tradingDays = 252`. Sabit seride `0` döner.
- **EWMA (RiskMetrics):**
  $$\sigma_t^2 = \lambda\,\sigma_{t-1}^2 + (1-\lambda)\,r_{t-1}^2, \qquad \lambda \in (0, 1) \text{ (varsayılan } 0.94\text{)}$$
  - Warm-up başlangıcı: `InitWindow == 1` ise $\sigma_0^2 = r_0^2$; `InitWindow >= 2` ise ilk `InitWindow` getirinin örneklem varyansı kullanılır.
- **Rolling volatility:** Her tarih için sondan geriye `window` uzunluklu pencerede yıllıklandırılmış örneklem standart sapması. Gözlem sayısı `minObs` altındaysa `Valid: false` döner.
- **OHLC Range-Based Estimators:** Yalnız $H \ge L > 0$, $O, C > 0$, $H \ge \max(O, C)$ ve $L \le \min(O, C)$ koşullarını sağlayan barlarla çalışır; aksi halde `ErrInvalidOHLC` döner.
  - **Parkinson:** $\sigma_P = \sqrt{\dfrac{1}{4 n \ln 2} \sum \left(\ln\dfrac{H_i}{L_i}\right)^2}\sqrt{\text{tradingDays}}$
  - **Garman-Klass:** $\sigma_{GK} = \sqrt{\dfrac{1}{n} \sum \left[0.5\left(\ln\dfrac{H_i}{L_i}\right)^2 - (2\ln 2 - 1)\left(\ln\dfrac{C_i}{O_i}\right)^2\right]}\sqrt{\text{tradingDays}}$

## 3. Beta ve Stabilite (`beta.go`)

- OLS piyasa modeli $r_i = \alpha + \beta r_m + \varepsilon$ ortak tarihlerde hizalanmış gözlemlerle tahmin edilir (`n >= 3`).
- Piyasa getiri varyansı sıfırsa `ErrZeroVariance` döner.
- $\text{SE}(\hat{\beta}) = \sqrt{\dfrac{\text{SSE}/(n-2)}{\sum (r_{m,t} - \bar{r}_m)^2}}$, güven aralığı Student-t dağılımı ($\text{df} = n - 2$, `internal/mathx/dist.StudentT`) ile $\hat{\beta} \pm t_{\text{df}, 1-\alpha/2}\,\text{SE}(\hat{\beta})$ biçimindedir.
- $R^2 = 1 - \text{SSE}/\text{SST}$ (sabit varlık serisinde `0` ve `ZERO_ASSET_VARIANCE` uyarısı).
- **Blume düzeltmesi:** $\beta_{\text{adj}} = 0.67\,\beta_{\text{raw}} + 0.33$.
- **Rolling beta & stability:** Her tarih pencere sonuna hizalanır; `minObs` altında veya sıfır piyasa varyansında `Valid: false` döner. `ComputeBetaStability` geçerli betalar üzerinde ortalama, standart sapma, min, max ve aralık üretir.

## 4. Kovaryans, Shrinkage ve PSD Raporlaması (`covariance.go`)

- Örneklem kovaryansı `linalg.CovarianceMatrix` (`T - 1` böleni) ile ortak tarihlerde, alfabetik sıralı varlık düzeninde hesaplanır.
- `config.CovarianceLedoitWolf` seçildiğinde, hedef matris $F = \mu I$ ($\mu = \text{trace}(S)/n$) olacak şekilde analitik Ledoit-Wolf (2004) daraltma yoğunluğu $\delta^* \in [0, 1]$ uygulanır. `cfg.Shrinkage` verilirse bu değer $\delta^*$ yerine kullanılır.
- Tahmin edilen matris `linalg.RepairPSDWithFloor(est, 0)` ile kontrol edilir; onarım yapıldıysa `PSDRepair` alanında ve `COVARIANCE_PSD_REPAIRED` uyarısıyla raporlanır.
- Korelasyon matrisi `linalg.CorrelationMatrix` ile türetilir; herhangi bir varlığın varyansı sıfırsa `HasCorrelation: false` ve `CORRELATION_UNDEFINED` uyarısı döner.

## 5. Value at Risk (VaR) ve Expected Shortfall (ES) (`var.go`)

- **İşaret ve `alpha` kuralı:** Güven düzeyi $c \in (0, 1)$, kuyruk olasılığı $\alpha = 1 - c$. VaR ve ES **pozitif zarar oranı** olarak raporlanır (`VaR = -q_α(r)`); `portfolioValue > 0` ise parasal karşılıklar `VaRMonetary` ve `ESMonetary` alanlarında verilir. Çıktı noktaları her zaman `Confidence` artan sırada döner.
- **Historical VaR/ES:** `stats.Quantile` (Hyndman & Fan Type 7 lineer interpolasyon) kullanılır. ES kuyruk politikası **dahil (inclusive)** (`r <= -VaR`) olarak sabittir. `horizon > 1` için çakışan kümülatif pencereler (`OverlappingHorizonReturns`) kullanılır ve `HISTORICAL_OVERLAPPING_WINDOWS` uyarısı üretilir.
- **Parametric Normal VaR/ES:** $\mu_h = \mu \cdot h$, $\sigma_h = \sigma \sqrt{h}$:
  $$\text{VaR}_\alpha = -(\mu_h + z_\alpha \sigma_h), \qquad \text{ES}_\alpha = -\mu_h + \sigma_h \frac{\phi(z_\alpha)}{\alpha}$$
  `horizon > 1` olduğunda `SQRT_TIME_SCALING_CAVEAT` uyarısı eklenir.
- **Cornish-Fisher VaR:** Dördüncü mertebeden çarpıklık/basıklık düzeltmesi (`stats.Skewness`, `stats.ExcessKurtosis`) uygulanır. Kapalı form ES tanımlı olmadığından `HasES: false` döner; aşırı moment (`|S|>3` veya `|K|>10`) ve monotonluk bozulması durumlarında uyarı üretilir.
- **Monte Carlo VaR/ES:** Çok varlıklı kovaryans `linalg.RepairPSDWithFloor(cov, 0)` ile denetlenip `linalg.PSDSquareRoot` ile ayrıştırılır. Normal veya birim varyanslı Student-t (`DoF > 2`) korelasyonlu şoklarla GBM horizon getirileri üretilir. `parallel.MapChunks` sayesinde sonuçlar sabit `seed` ile worker sayısından bağımsız (deterministik), sınırlı ve `context.Context` iptaline duyarlıdır.

## 6. Drawdown ve Performans Oranları (`drawdown.go`, `ratios.go`)

- **Drawdown eğrisi:** $\text{DD}_t = (\max_{s \le t} V_s - V_t) / \max_{s \le t} V_s$.
- **Epizotlar ve süre birimi:** Süreler gözlem barı cinsindendir (`DurationBars`, `PeakToTroughBars`, `RecoveryBars`). Toparlanmamış epizotlarda `Recovered: false`, `RecoveryDate: ""` ve `RecoveryBars: 0` döner. Top-N sıralaması deterministiktir: `MaxDrawdown` azalan, `DurationBars` azalan, `StartDate` artan, `TroughDate` artan.
- **Performans oranları (`PeriodsPerYear = P`):**
  - **Sharpe:** $\dfrac{\bar{r}_{ex}\cdot P}{\sigma(r_{ex})\sqrt{P}}$ ($r_{ex} = r_p - r_f$)
  - **Sortino:** $\dfrac{\bar{r}_{ex}\cdot P}{\sqrt{\frac{1}{n}\sum \min(0, r_p - \tau)^2}\sqrt{P}}$ ($\tau$ varsayılan `0`; `UseRiskFreeAsDownsideTarget: true` ile dönemsel $r_f$)
  - **Treynor:** $\dfrac{\bar{r}_{ex}\cdot P}{\beta_p}$
  - **Calmar:** $\dfrac{\text{CAGR}}{\text{MaxDD}}$
  - **Tracking Error:** $\sigma(r_p - r_b)\sqrt{P}$, **Information Ratio:** $\dfrac{\overline{r_p - r_b}\cdot P}{\text{TE}}$
- Sıfır payda veya eksik benchmark durumunda `NaN`/`Inf` yerine `RatioValue{Available: false, Reason: ...}` döner. Zaman serisi `RiskFreeSeries` hizalamasında `AlignForwardFill` seçilirse `SERIES_FORWARD_FILLED` uyarısı üretilir.

## 7. VaR Backtesting (`backtest.go`)

- **İstisna kuralı:** Kesin aşım — gerçekleşen zarar `-r_t > VaR_t`.
- **Kupiec POF ($\chi^2(1)$):** $LR_{POF} = -2\ln[(1-p)^{T-x}p^x] + 2\ln[(1-x/T)^{T-x}(x/T)^x]$; sınır durumlar (`x=0` ve `x=T`) `0*ln(0)=0` limiti ile hesaplanır.
- **Christoffersen bağımsızlık ($\chi^2(1)$) ve koşullu kapsam ($\chi^2(2)$):** Geçiş sayıları `(n00, n01, n10, n11)` üzerinden `LR_IND`, ardından `LR_CC = LR_POF + LR_IND` hesaplanır. P-değerleri `dist.ChiSquare.Survival` ile elde edilir.
- **Basel traffic-light:** `Binomial(T, α)` kümülatif olasılığı $P(X \le x)$ ile sınıflanır (`< 0.95` green, `[0.95, 0.9999)` yellow, `≥ 0.9999` red). `T=250, %99` için klasik Basel (1996) eşikleriyle (`0..4` yeşil, `5..9` sarı, `10+` kırmızı) birebir örtüşür.
- **Lookahead koruması:** `RollingVaRBacktest`, `i` tarihli tahmin için tahminleyiciye yalnız `returns[i-W : i]` aralığının taze kopyasını verir. Backtest ileri dönem başarısını garanti etmez; `T < 250` olduğunda `BACKTEST_LOW_SAMPLE_POWER` uyarısı eklenir.

## 8. Risk Attribution ve Stres Testi (`attribution.go`, `stress.go`)

- **Euler volatilite ayrıştırması:** $\text{MCR}_i = (\Sigma w)_i / \sigma_p$, $\text{CCR}_i = w_i \cdot \text{MCR}_i$; toplamı `VolSumDelta` toleransı içinde $\sigma_p$'ye eşittir. Sıfır varyansta `ErrZeroVariance` döner.
- **Parametric normal VaR ayrıştırması:** Normal dağılım, doğrusal P&L ve $\sqrt{h}$ ölçekleme varsayımları `Assumptions` alanında açıkça raporlanır.
- **Tarihsel stres replay:** Seçilen tarih penceresindeki ortak tarihlerde **mevcut statik ağırlıklar** (`WeightBasis: "current_weights"`) yeniden oynatılır.
- **Faktör şokları:** `fraction`, `percent` ve `bps` birimleri doğrulanıp ondalık orana çevrilir; `BetaSource` sonuçta görünür ve eşleşmeyen varlıklar için `FACTOR_BETA_MISSING` uyarısı üretilir.
- **Reverse stress:** Hedef kayıp için $[-maxAbsShock, maxAbsShock]$ sınırları içinde en küçük skaler şok (`analytic_bounded_linear`) hesaplanır; sıfır duyarlılık veya sınır aşımı `ErrUnreachableTarget` ile reddedilir. Tüm stres çıktıları olasılık tahmini/VaR değildir (`StressCaveat`).




