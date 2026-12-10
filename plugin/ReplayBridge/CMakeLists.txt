cmake_minimum_required(VERSION 3.21)
project(ReplayBridge VERSION 0.1.0 LANGUAGES CXX)

if(NOT MSVC)
  message(FATAL_ERROR "ReplayBridge is a BakkesMod plugin and must be built with MSVC (x64).")
endif()

set(BAKKESMOD_SDK "$ENV{APPDATA}/bakkesmod/bakkesmod/bakkesmodsdk" CACHE PATH "BakkesMod SDK folder (contains include/ and lib/)")
option(REPLAYBRIDGE_DEPLOY "Copy the built DLL into the BakkesMod plugins folder" OFF)

if(NOT EXISTS "${BAKKESMOD_SDK}/include/bakkesmod/plugin/bakkesmodplugin.h")
  message(FATAL_ERROR "BakkesMod SDK not found at ${BAKKESMOD_SDK}. Install BakkesMod or pass -DBAKKESMOD_SDK=<path>.")
endif()

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
# BakkesMod plugins use the dynamic release CRT.
set(CMAKE_MSVC_RUNTIME_LIBRARY "MultiThreadedDLL")

add_library(ReplayBridge SHARED
  src/ReplayBridge.cpp
  src/Bridge.cpp
  src/Cosmetics.cpp
  src/Reflection.cpp
  src/PipeServer.cpp
  src/Dispatcher.cpp
  src/Scanner.cpp
  src/CameraTrack.cpp
  src/handlers/ReplayHandlers.cpp
  src/handlers/SceneHandlers.cpp
  src/handlers/CameraHandlers.cpp
  src/handlers/MiscHandlers.cpp
  src/handlers/DebugHandlers.cpp
  src/handlers/FxHandlers.cpp
  src/handlers/TelemetryHandlers.cpp
)

target_include_directories(ReplayBridge PRIVATE
  src
  third_party
  "${BAKKESMOD_SDK}/include"
)
target_link_directories(ReplayBridge PRIVATE "${BAKKESMOD_SDK}/lib")
target_link_libraries(ReplayBridge PRIVATE pluginsdk)
target_compile_definitions(ReplayBridge PRIVATE
  WIN32_LEAN_AND_MEAN NOMINMAX _CRT_SECURE_NO_WARNINGS
  REPLAYBRIDGE_VERSION="${PROJECT_VERSION}"
)
target_compile_options(ReplayBridge PRIVATE /W4 /permissive- /utf-8 /wd4100 /wd4251)
target_precompile_headers(ReplayBridge PRIVATE src/pch.h)

if(REPLAYBRIDGE_DEPLOY)
  add_custom_command(TARGET ReplayBridge POST_BUILD
    COMMAND ${CMAKE_COMMAND} -E copy_if_different
      "$<TARGET_FILE:ReplayBridge>"
      "$ENV{APPDATA}/bakkesmod/bakkesmod/plugins/ReplayBridge.dll"
    COMMENT "Deploying ReplayBridge.dll to BakkesMod plugins")
endif()
