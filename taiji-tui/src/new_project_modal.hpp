#pragma once

#include <tuinator/tuinator.hpp>

#include <functional>
#include <string>

class NewProjectModal : public tuinator::Widget {
  public:
    explicit NewProjectModal(tuinator::Theme theme);

    bool is_open() const { return open_; }
    void open(std::function<void(const std::string& name)> on_submit);
    void close();

    std::string_view widget_type_name() const override { return "NewProjectModal"; }

    tuinator::Size preferred_size() const override;
    void layout(tuinator::Rect bounds) override;
    void paint(tuinator::PaintContext& ctx) const override;
    bool handle_event(const tuinator::Event& event) override;
    tuinator::Widget* hit_test(tuinator::Point point) override;
    tuinator::Widget* hit_test_focusable(tuinator::Point point) override;
    bool captures_keyboard() const override { return open_; }
    bool captures_pointer() const override { return open_; }

  private:
    tuinator::Rect panel_rect() const;

    tuinator::Theme theme_;
    bool open_ = false;
    std::string buffer_;
    std::string error_;
    std::function<void(const std::string& name)> on_submit_;
};
