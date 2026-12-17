#pragma once

#include <windows.h>

#include <algorithm>
#include <atomic>
#include <chrono>
#include <cmath>
#include <deque>
#include <filesystem>
#include <fstream>
#include <format>
#include <functional>
#include <map>
#include <memory>
#include <mutex>
#include <optional>
#include <set>
#include <string>
#include <thread>
#include <unordered_map>
#include <vector>

#include "bakkesmod/plugin/bakkesmodplugin.h"
#include "bakkesmod/wrappers/includes.h"
#include "bakkesmod/wrappers/Engine/WorldInfoWrapper.h"
#include "bakkesmod/wrappers/GameEvent/ReplayDirectorWrapper.h"
#include "bakkesmod/wrappers/GameObject/CameraSettingsActorWrapper.h"
#include "bakkesmod/wrappers/GameObject/ReplayManagerWrapper.h"
#include "bakkesmod/wrappers/ReplayServerWrapper.h"
#include "bakkesmod/wrappers/ReplayViewerDataWrapper.h"
#include "bakkesmod/wrappers/SpectatorHUDWrapper.h"
#include "bakkesmod/wrappers/UniqueIDWrapper.h"

#include "nlohmann/json.hpp"

using json = nlohmann::json;
