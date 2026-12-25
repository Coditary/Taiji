#pragma once

#include <tuinator/tuinator.hpp>

#include <string>
#include <vector>

class ContextPanel : public tuinator::Widget {
  public:
    struct BreakdownItem {
        std::string id;
        std::string label;
        int tokens = 0;
        int count = 0;

        bool operator==(const BreakdownItem& other) const {
            return id == other.id && label == other.label && tokens == other.tokens && count == other.count;
        }
    };

    explicit ContextPanel(tuinator::Theme theme);

    void set_stats(int tokens, int context_window, double used_pct, double cost_usd);
    void set_model_label(std::string model);
    void set_thinking_mode(std::string mode);
    void set_show_cost(bool show);
    void set_bar_style(std::string style);
    void set_breakdown(std::vector<BreakdownItem> items);
    bool is_breakdown_expanded() const;
    void set_use_speed_metric(bool use_speed);
    void set_speed_tok_per_sec(double tps);
    void tick(int dt_ms);

    int tokens() const { return tokens_; }
    int context_window() const { return context_window_; }
    double used_pct() const { return used_pct_; }
    const std::vector<BreakdownItem>& breakdown() const { return breakdown_; }
    const std::string& model_label() const { return model_label_; }

    std::string_view widget_type_name() const override { return "ContextPanel"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    void collect_focusable(std::vector<tuinator::Widget*>& out) override;

  private:
    tuinator::Theme theme_;
    int tokens_ = 0;
    int context_window_ = 0;
    double used_pct_ = 0.0;
    double cost_usd_ = 0.0;
    std::string model_label_;
    std::string thinking_mode_;
    std::string bar_style_ = "subcell";
    std::vector<BreakdownItem> breakdown_;
    bool breakdown_expanded_ = false;
    bool suppress_release_ = false;
    bool show_cost_ = true;
    bool use_speed_metric_ = false;
    double speed_tok_per_sec_ = 0.0;
    double display_used_pct_ = 0.0;
    int sample_accum_ms_ = 0;
    std::vector<double> speed_samples_;
};
