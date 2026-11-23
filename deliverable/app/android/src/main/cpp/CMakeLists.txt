cmake_minimum_required(VERSION 3.22.1)
project(most_jni C)

# MOST_CORE_DIR is passed by Gradle: deliverable/build/core-android (see scripts/build-core-android.sh).
add_library(most SHARED IMPORTED)
set_target_properties(most PROPERTIES IMPORTED_LOCATION ${MOST_CORE_DIR}/jniLibs/${ANDROID_ABI}/libmost.so)

add_library(most_jni SHARED most_jni.c)
target_include_directories(most_jni PRIVATE ${MOST_CORE_DIR}/include)
target_link_libraries(most_jni most log)
target_link_options(most_jni PRIVATE "-Wl,-z,max-page-size=16384")
