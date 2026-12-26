#pragma once

#include <tuinator/render/terminal_image.hpp>
#include <tuinator/render/theme.hpp>

#include <string>
#include <vector>

enum class ComposerChipKind {
    AgentMode,
    Skill,
    Context,
    File,
    GitDiff,
    Clipboard,
    Terminal,
    McpFilter,
    Thinking,
    WebSearch,
    DeepResearch,
    CreateImage,
};

/// Returns true for tool/mode chips rendered in the composer bottom toolbar.
/// Returns false for context/file attachments rendered above the prompt input.
bool composer_chip_is_tool(ComposerChipKind kind);

struct ComposerChip {
    ComposerChipKind kind = ComposerChipKind::AgentMode;
    std::string id;
    std::string label;
    std::string payload;
    tuinator::Rgb color{169, 177, 214};
    std::uint64_t size_bytes = 0;
};

struct ComposerImageAttachment {
    std::string id;
    std::string label;
    std::string source_path;
    std::uint64_t size_bytes = 0;
    tuinator::TerminalImage image;
    bool loading = false;
};

constexpr int kComposerImageThumbCols = 14;
constexpr int kComposerImageThumbRows = 4;
constexpr int kComposerImageChipWidth = 26;
constexpr int kComposerImageChipHeight = kComposerImageThumbRows + 2;

std::string composer_build_outgoing_message(const std::string& user_text, const std::vector<ComposerChip>& chips,
                                            const std::vector<ComposerImageAttachment>& images,
                                            const std::string& work_dir);

std::string composer_persist_image_attachment(const ComposerImageAttachment& image, const std::string& work_dir);
