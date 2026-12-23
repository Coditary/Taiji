import java.io.File
import java.security.MessageDigest

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val appVersionCode = 2
val appVersionName = "0.2.0"
val generatedAssetsDir = layout.buildDirectory.dir("generated/taijiBuildMeta/assets")

val generateTaijiBuildMetadata by tasks.registering {
    val srcMainDir = project.file("src/main")
    val buildFileRef = project.file("build.gradle.kts")
    inputs.dir(srcMainDir)
    inputs.file(buildFileRef)
    outputs.dir(generatedAssetsDir)

    doLast {
        val md = MessageDigest.getInstance("SHA-256")
        md.update("v=$appVersionCode:$appVersionName\n".toByteArray(Charsets.UTF_8))

        val files = mutableListOf<File>()
        if (buildFileRef.isFile) files.add(buildFileRef)
        if (srcMainDir.isDirectory) {
            srcMainDir.walkTopDown()
                .filter { it.isFile }
                .forEach { files.add(it) }
        }
        files.sortBy { it.relativeTo(project.projectDir).path.replace('\\', '/') }
        for (f in files) {
            val rel = f.relativeTo(project.projectDir).path.replace('\\', '/')
            md.update(rel.toByteArray(Charsets.UTF_8))
            md.update(0)
            md.update(f.readBytes())
            md.update(0)
        }
        val buildId = md.digest().joinToString("") { "%02x".format(it) }.take(12)

        val outDir = generatedAssetsDir.get().asFile
        outDir.mkdirs()
        File(outDir, "taiji-build.json").writeText(
            """{"version_code":$appVersionCode,"version_name":"$appVersionName","build_id":"$buildId"}""",
            Charsets.UTF_8,
        )
    }
}

android {
    namespace = "dev.coditary.taiji"
    compileSdk = 35

    defaultConfig {
        applicationId = "dev.coditary.taiji"
        minSdk = 26
        targetSdk = 35
        versionCode = appVersionCode
        versionName = appVersionName
    }

    sourceSets {
        getByName("main") {
            assets.srcDir(generatedAssetsDir)
        }
    }

    signingConfigs {
        create("taijiRelease") {
            val ksPath = System.getenv("TAIJI_KEYSTORE_FILE")
                ?: rootProject.file(".keystore/taiji-release.keystore").absolutePath
            storeFile = file(ksPath)
            storePassword = System.getenv("TAIJI_KEYSTORE_PASSWORD") ?: "taiji-local-keystore"
            keyAlias = System.getenv("TAIJI_KEY_ALIAS") ?: "taiji"
            keyPassword = System.getenv("TAIJI_KEY_PASSWORD") ?: "taiji-local-keystore"
            enableV1Signing = false
            enableV2Signing = true
            enableV3Signing = true
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            signingConfig = signingConfigs.getByName("taijiRelease")
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
        debug {
            isMinifyEnabled = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    kotlinOptions {
        jvmTarget = "17"
    }
}

tasks.named("preBuild").configure {
    dependsOn(generateTaijiBuildMetadata)
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("androidx.activity:activity-ktx:1.9.3")
    implementation("androidx.camera:camera-core:1.4.1")
    implementation("androidx.camera:camera-camera2:1.4.1")
    implementation("androidx.camera:camera-lifecycle:1.4.1")
    implementation("androidx.camera:camera-view:1.4.1")
    implementation("com.google.zxing:core:3.5.3")

    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}
