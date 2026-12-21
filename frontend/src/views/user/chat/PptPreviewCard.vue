<template>
  <div
    class="mt-3 overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900"
  >
    <!-- 顶部控制栏：标题、主题换肤、路演与 .pptx 导出 -->
    <div
      class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 bg-gray-50/80 px-3.5 py-2.5 dark:border-dark-700 dark:bg-dark-800/80"
    >
      <div class="flex min-w-0 items-center gap-2">
        <span
          class="inline-flex shrink-0 items-center rounded-md bg-amber-500/15 px-2 py-0.5 text-[11px] font-semibold text-amber-700 dark:text-amber-300"
        >
          PPT · {{ slides.length }}P
        </span>
        <h4 class="truncate text-sm font-semibold text-gray-900 dark:text-white">
          {{ localDeck.title }}
        </h4>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <!-- 四套视觉主题实时换肤 -->
        <div class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-1.5 py-1 dark:border-dark-600 dark:bg-dark-800">
          <button
            v-for="th in themeList"
            :key="th.id"
            type="button"
            class="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium transition"
            :class="
              activeThemeId === th.id
                ? 'bg-primary-600 text-white'
                : 'text-gray-600 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700'
            "
            :title="isEn ? th.nameEn : th.nameZh"
            @click="switchTheme(th.id)"
          >
            <span class="h-2.5 w-2.5 rounded-full border border-black/10" :style="{ backgroundColor: th.accent }" />
            <span class="hidden sm:inline">{{ isEn ? th.nameEn.split(' ')[0] : th.nameZh }}</span>
          </button>
        </div>

        <!-- 原地文字编辑开关 -->
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium transition"
          :class="
            inlineEdit
              ? 'border-primary-500 bg-primary-500/10 text-primary-600 dark:text-primary-300'
              : 'border-gray-200 bg-white text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200'
          "
          @click="inlineEdit = !inlineEdit"
        >
          <Icon name="edit" size="xs" />
          {{ inlineEdit ? t('chatStudio.ppt.doneEdit') : t('chatStudio.ppt.editSlide') }}
        </button>

        <!-- 全屏路演 -->
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-dark-700"
          @click="fullscreen = true"
        >
          <Icon name="play" size="xs" />
          {{ t('chatStudio.ppt.present') }}
        </button>

        <!-- 导出标准 .pptx -->
        <button
          type="button"
          :disabled="exporting"
          class="inline-flex items-center gap-1 rounded-lg bg-primary-600 px-2.5 py-1 text-xs font-medium text-white transition hover:bg-primary-500 disabled:opacity-50"
          @click="handleExportPptx"
        >
          <Icon name="download" size="xs" />
          {{ exporting ? t('common.processing') : t('chatStudio.ppt.exportPptx') }}
        </button>
      </div>
    </div>

    <!-- 16:9 交互式幻灯片主舞台 -->
    <div class="p-3 sm:p-4">
      <div
        v-if="currentSlide"
        class="relative aspect-video w-full overflow-hidden rounded-xl border shadow-inner transition-colors"
        :style="slideContainerStyle"
      >
        <!-- 顶部主题装饰色带（内容页） -->
        <div
          v-if="currentSlide.layout !== 'cover' && currentSlide.layout !== 'closing'"
          class="h-1.5 w-full"
          :style="{ backgroundColor: themeSpec.accent }"
        />

        <!-- 版式 1：封面页 (cover) -->
        <div
          v-if="currentSlide.layout === 'cover'"
          class="flex h-full items-center justify-between gap-6 p-6 sm:p-10"
        >
          <div class="flex min-w-0 flex-1 items-start gap-4">
            <div class="mt-1 h-20 w-1.5 shrink-0 rounded-full" :style="{ backgroundColor: themeSpec.accent }" />
            <div class="min-w-0 flex-1 space-y-3">
              <input
                v-if="inlineEdit"
                v-model="currentSlide.title"
                class="w-full rounded border border-white/20 bg-black/20 px-2 py-1 text-xl font-bold sm:text-3xl"
                :style="{ color: themeSpec.coverText }"
                @change="emitDeckChange"
              />
              <h2 v-else class="text-xl font-bold leading-tight sm:text-3xl" :style="{ color: themeSpec.coverText }">
                {{ currentSlide.title }}
              </h2>

              <input
                v-if="inlineEdit"
                v-model="currentSlide.subtitle"
                class="w-full rounded border border-white/20 bg-black/20 px-2 py-1 text-xs sm:text-base"
                :style="{ color: themeSpec.coverMuted }"
                @change="emitDeckChange"
              />
              <p
                v-else-if="currentSlide.subtitle || localDeck.subtitle"
                class="text-xs sm:text-base"
                :style="{ color: themeSpec.coverMuted }"
              >
                {{ currentSlide.subtitle || localDeck.subtitle }}
              </p>
            </div>
          </div>

          <div v-if="currentSlide.imageDataUrl" class="relative hidden h-full w-2/5 shrink-0 sm:block">
            <img :src="currentSlide.imageDataUrl" alt="" class="h-full w-full rounded-xl object-cover shadow-lg" />
          </div>
        </div>

        <!-- 版式 2：结束致谢页 (closing) -->
        <div
          v-else-if="currentSlide.layout === 'closing'"
          class="flex h-full flex-col items-center justify-center p-6 text-center sm:p-10"
        >
          <div class="mb-4 h-1.5 w-16 rounded-full" :style="{ backgroundColor: themeSpec.accent }" />
          <input
            v-if="inlineEdit"
            v-model="currentSlide.title"
            class="w-full max-w-lg rounded border border-white/20 bg-black/20 px-3 py-1 text-center text-2xl font-bold sm:text-4xl"
            :style="{ color: themeSpec.coverText }"
            @change="emitDeckChange"
          />
          <h2 v-else class="text-2xl font-bold sm:text-4xl" :style="{ color: themeSpec.coverText }">
            {{ currentSlide.title }}
          </h2>
          <p
            v-if="currentSlide.subtitle && !inlineEdit"
            class="mt-3 max-w-xl text-xs sm:text-base"
            :style="{ color: themeSpec.coverMuted }"
          >
            {{ currentSlide.subtitle }}
          </p>
          <input
            v-else-if="inlineEdit"
            v-model="currentSlide.subtitle"
            class="mt-3 w-full max-w-lg rounded border border-white/20 bg-black/20 px-3 py-1 text-center text-xs sm:text-base"
            :style="{ color: themeSpec.coverMuted }"
            @change="emitDeckChange"
          />
        </div>

        <!-- 版式 3/4/5/6：正文内容页（agenda / bullets / two-column / metrics） -->
        <div v-else class="flex h-[calc(100%-6px)] flex-col justify-between overflow-y-auto p-5 sm:p-7">
          <div>
            <!-- 页头标题区 -->
            <div class="mb-3">
              <input
                v-if="inlineEdit"
                v-model="currentSlide.title"
                class="w-full rounded border px-2 py-1 text-base font-bold sm:text-xl"
                :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.cardBg }"
                @change="emitDeckChange"
              />
              <h3 v-else class="text-base font-bold sm:text-xl" :style="{ color: themeSpec.text }">
                {{ currentSlide.title }}
              </h3>

              <input
                v-if="inlineEdit"
                v-model="currentSlide.subtitle"
                :placeholder="t('chatStudio.ppt.subtitlePlaceholder')"
                class="mt-1 w-full rounded border px-2 py-0.5 text-xs"
                :style="{ color: themeSpec.muted, borderColor: themeSpec.border, backgroundColor: themeSpec.cardBg }"
                @change="emitDeckChange"
              />
              <p v-else-if="currentSlide.subtitle" class="mt-0.5 text-xs sm:text-sm" :style="{ color: themeSpec.muted }">
                {{ currentSlide.subtitle }}
              </p>
            </div>

            <!-- 双栏对比版式 (two-column) -->
            <div v-if="currentSlide.layout === 'two-column'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div
                class="rounded-xl border p-3.5"
                :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
              >
                <input
                  v-if="inlineEdit"
                  v-model="currentSlide.leftTitle"
                  placeholder="01"
                  class="mb-2 w-full rounded border px-2 py-0.5 text-xs font-bold sm:text-sm"
                  :style="{ color: themeSpec.accent, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                  @change="emitDeckChange"
                />
                <div v-else class="mb-2 text-xs font-bold sm:text-sm" :style="{ color: themeSpec.accent }">
                  {{ currentSlide.leftTitle || '01' }}
                </div>
                <template v-if="inlineEdit">
                  <div v-for="(_, bi) in currentSlide.leftBullets || []" :key="bi" class="mb-1.5 flex items-center gap-1">
                    <input
                      v-model="currentSlide.leftBullets![bi]"
                      class="flex-1 rounded border px-2 py-0.5 text-xs"
                      :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                      @change="emitDeckChange"
                    />
                    <button type="button" class="rounded p-0.5 text-red-500 hover:bg-red-500/10" @click="removeColumnBullet('leftBullets', bi)">
                      <Icon name="x" size="xs" />
                    </button>
                  </div>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] font-medium"
                    :style="{ color: themeSpec.accent, borderColor: themeSpec.border }"
                    @click="addColumnBullet('leftBullets')"
                  >
                    <Icon name="plus" size="xs" />
                    {{ t('chatStudio.ppt.addBullet') }}
                  </button>
                </template>
                <ul v-else class="space-y-1.5 text-xs sm:text-sm" :style="{ color: themeSpec.text }">
                  <li v-for="(b, bi) in currentSlide.leftBullets || []" :key="bi" class="flex items-start gap-1.5">
                    <span :style="{ color: themeSpec.accent }">•</span>
                    <span>{{ b }}</span>
                  </li>
                </ul>
              </div>
              <div
                class="rounded-xl border p-3.5"
                :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
              >
                <input
                  v-if="inlineEdit"
                  v-model="currentSlide.rightTitle"
                  placeholder="02"
                  class="mb-2 w-full rounded border px-2 py-0.5 text-xs font-bold sm:text-sm"
                  :style="{ color: themeSpec.accent, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                  @change="emitDeckChange"
                />
                <div v-else class="mb-2 text-xs font-bold sm:text-sm" :style="{ color: themeSpec.accent }">
                  {{ currentSlide.rightTitle || '02' }}
                </div>
                <template v-if="inlineEdit">
                  <div v-for="(_, bi) in currentSlide.rightBullets || []" :key="bi" class="mb-1.5 flex items-center gap-1">
                    <input
                      v-model="currentSlide.rightBullets![bi]"
                      class="flex-1 rounded border px-2 py-0.5 text-xs"
                      :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                      @change="emitDeckChange"
                    />
                    <button type="button" class="rounded p-0.5 text-red-500 hover:bg-red-500/10" @click="removeColumnBullet('rightBullets', bi)">
                      <Icon name="x" size="xs" />
                    </button>
                  </div>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[11px] font-medium"
                    :style="{ color: themeSpec.accent, borderColor: themeSpec.border }"
                    @click="addColumnBullet('rightBullets')"
                  >
                    <Icon name="plus" size="xs" />
                    {{ t('chatStudio.ppt.addBullet') }}
                  </button>
                </template>
                <ul v-else class="space-y-1.5 text-xs sm:text-sm" :style="{ color: themeSpec.text }">
                  <li v-for="(b, bi) in currentSlide.rightBullets || []" :key="bi" class="flex items-start gap-1.5">
                    <span :style="{ color: themeSpec.accent }">•</span>
                    <span>{{ b }}</span>
                  </li>
                </ul>
              </div>
            </div>

            <!-- 核心指标卡片版式 (metrics) -->
            <div v-else-if="currentSlide.layout === 'metrics' && currentSlide.metrics?.length" class="space-y-3">
              <div class="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                <div
                  v-for="(m, mi) in currentSlide.metrics.slice(0, 4)"
                  :key="mi"
                  class="rounded-xl border p-3"
                  :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
                >
                  <template v-if="inlineEdit">
                    <input
                      v-model="m.value"
                      class="w-full rounded border px-1.5 py-0.5 text-sm font-extrabold sm:text-base"
                      :style="{ color: themeSpec.accent, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                      @change="emitDeckChange"
                    />
                    <input
                      v-model="m.label"
                      class="mt-1 w-full rounded border px-1.5 py-0.5 text-xs font-semibold"
                      :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                      @change="emitDeckChange"
                    />
                    <input
                      v-model="m.desc"
                      class="mt-1 w-full rounded border px-1.5 py-0.5 text-[11px]"
                      :style="{ color: themeSpec.muted, borderColor: themeSpec.border, backgroundColor: themeSpec.bg }"
                      @change="emitDeckChange"
                    />
                  </template>
                  <template v-else>
                    <div class="text-lg font-extrabold sm:text-2xl" :style="{ color: themeSpec.accent }">
                      {{ m.value }}
                    </div>
                    <div class="mt-1 text-xs font-semibold" :style="{ color: themeSpec.text }">
                      {{ m.label }}
                    </div>
                    <div v-if="m.desc" class="mt-0.5 text-[11px]" :style="{ color: themeSpec.muted }">
                      {{ m.desc }}
                    </div>
                  </template>
                </div>
              </div>
              <template v-if="inlineEdit">
                <div v-for="(_, bi) in currentSlide.bullets || []" :key="bi" class="flex items-center gap-1.5">
                  <input
                    v-model="currentSlide.bullets![bi]"
                    class="flex-1 rounded border px-2 py-0.5 text-xs"
                    :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.cardBg }"
                    @change="emitDeckChange"
                  />
                  <button type="button" class="rounded p-0.5 text-red-500 hover:bg-red-500/10" @click="removeBullet(bi)">
                    <Icon name="x" size="xs" />
                  </button>
                </div>
              </template>
              <ul v-else-if="currentSlide.bullets?.length" class="space-y-1 text-xs sm:text-sm" :style="{ color: themeSpec.text }">
                <li v-for="(b, bi) in currentSlide.bullets" :key="bi" class="flex items-start gap-2">
                  <span :style="{ color: themeSpec.accent }">•</span>
                  <span>{{ b }}</span>
                </li>
              </ul>
            </div>

            <!-- 标准要点 / 目录版式（支持右侧 AI 配图） -->
            <div v-else class="flex items-start gap-4">
              <div class="min-w-0 flex-1 space-y-2">
                <template v-if="inlineEdit">
                  <div
                    v-for="(_, bi) in currentSlide.bullets || []"
                    :key="bi"
                    class="flex items-center gap-1.5"
                  >
                    <input
                      v-model="currentSlide.bullets![bi]"
                      class="flex-1 rounded border px-2 py-1 text-xs"
                      :style="{ color: themeSpec.text, borderColor: themeSpec.border, backgroundColor: themeSpec.cardBg }"
                      @change="emitDeckChange"
                    />
                    <button
                      type="button"
                      class="rounded p-1 text-red-500 hover:bg-red-500/10"
                      @click="removeBullet(bi)"
                    >
                      <Icon name="x" size="xs" />
                    </button>
                  </div>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border px-2 py-1 text-xs font-medium"
                    :style="{ color: themeSpec.accent, borderColor: themeSpec.border }"
                    @click="addBullet"
                  >
                    <Icon name="plus" size="xs" />
                    {{ t('chatStudio.ppt.addBullet') }}
                  </button>
                </template>
                <ul v-else class="space-y-2 text-xs sm:text-sm" :style="{ color: themeSpec.text }">
                  <li v-for="(b, bi) in currentSlide.bullets || []" :key="bi" class="flex items-start gap-2 leading-relaxed">
                    <span
                      class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full"
                      :style="{ backgroundColor: themeSpec.accent }"
                    />
                    <span>{{ b }}</span>
                  </li>
                </ul>
              </div>

              <div v-if="currentSlide.imageDataUrl" class="hidden w-2/5 shrink-0 sm:block">
                <img :src="currentSlide.imageDataUrl" alt="" class="aspect-4/3 w-full rounded-xl object-cover shadow" />
              </div>
            </div>
          </div>

          <!-- 页脚页码 -->
          <div class="mt-2 flex items-center justify-between text-[11px]" :style="{ color: themeSpec.muted }">
            <span class="truncate">{{ localDeck.title }}</span>
            <span>{{ currentIndex + 1 }} / {{ slides.length }}</span>
          </div>
        </div>
      </div>

      <!-- 单页操作栏：翻页、单页 AI 重写、单页 AI 配图、演讲备注 -->
      <div class="mt-3 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            :disabled="currentIndex <= 0"
            class="inline-flex items-center rounded-lg border border-gray-200 px-2 py-1 text-xs text-gray-700 hover:bg-gray-50 disabled:opacity-40 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
            @click="currentIndex = Math.max(0, currentIndex - 1)"
          >
            <Icon name="chevronLeft" size="xs" />
          </button>
          <span class="px-1.5 text-xs font-medium text-gray-600 dark:text-dark-300">
            {{ currentIndex + 1 }} / {{ slides.length }}
          </span>
          <button
            type="button"
            :disabled="currentIndex >= slides.length - 1"
            class="inline-flex items-center rounded-lg border border-gray-200 px-2 py-1 text-xs text-gray-700 hover:bg-gray-50 disabled:opacity-40 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
            @click="currentIndex = Math.min(slides.length - 1, currentIndex + 1)"
          >
            <Icon name="chevronRight" size="xs" />
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-if="apiKey && chatModel"
            type="button"
            :disabled="slideBusy"
            class="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-50 disabled:opacity-50 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
            @click="showRewriteBar = !showRewriteBar"
          >
            <Icon name="sparkles" size="xs" />
            {{ t('chatStudio.ppt.rewriteSlide') }}
          </button>

          <button
            v-if="apiKey && imageModel && currentSlide && (currentSlide.layout === 'cover' || currentSlide.layout === 'bullets')"
            type="button"
            :disabled="slideBusy"
            class="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-50 disabled:opacity-50 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
            @click="handleIllustrateSlide"
          >
            <Icon name="image" size="xs" />
            {{ slideBusy ? t('common.processing') : t('chatStudio.ppt.illustrateSlide') }}
          </button>

          <button
            v-if="currentSlide?.notes"
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-2.5 py-1 text-xs text-gray-600 hover:bg-gray-50 dark:border-dark-700 dark:text-dark-300 dark:hover:bg-dark-800"
            @click="showNotes = !showNotes"
          >
            <Icon name="document" size="xs" />
            {{ t('chatStudio.ppt.speakerNotes') }}
          </button>
        </div>
      </div>

      <!-- 单页 AI 重写输入条 -->
      <div
        v-if="showRewriteBar"
        class="mt-2.5 flex items-center gap-2 rounded-xl border border-primary-200 bg-primary-50/50 p-2 dark:border-primary-900/50 dark:bg-primary-950/20"
      >
        <input
          v-model="rewriteInstruction"
          type="text"
          :placeholder="t('chatStudio.ppt.rewritePlaceholder')"
          class="min-w-0 flex-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs text-gray-800 focus:border-primary-500 focus:outline-none dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100"
          @keydown.enter.prevent="handleRewriteSlide"
        />
        <button
          type="button"
          :disabled="slideBusy"
          class="rounded-lg bg-primary-600 px-3 py-1 text-xs font-medium text-white hover:bg-primary-500 disabled:opacity-50"
          @click="handleRewriteSlide"
        >
          {{ slideBusy ? t('common.processing') : t('common.apply') }}
        </button>
      </div>

      <p v-if="slideError" class="mt-2 text-xs text-red-600 dark:text-red-400">{{ slideError }}</p>

      <!-- 演讲者备注面板 -->
      <div
        v-if="showNotes && currentSlide?.notes"
        class="mt-2.5 rounded-xl border border-gray-200 bg-gray-50 p-3 text-xs leading-relaxed text-gray-600 dark:border-dark-700 dark:bg-dark-800/70 dark:text-dark-300"
      >
        <span class="font-semibold text-gray-800 dark:text-dark-100">{{ t('chatStudio.ppt.speakerNotes') }}：</span>
        {{ currentSlide.notes }}
      </div>

      <!-- 底部缩略图胶片条 -->
      <div class="mt-3 flex gap-2 overflow-x-auto pb-1">
        <button
          v-for="(sl, idx) in slides"
          :key="idx"
          type="button"
          class="group flex w-28 shrink-0 flex-col rounded-lg border p-2 text-left transition"
          :class="
            idx === currentIndex
              ? 'border-primary-500 bg-primary-500/10 ring-1 ring-primary-500/30'
              : 'border-gray-200 bg-gray-50/60 hover:border-gray-300 dark:border-dark-700 dark:bg-dark-800/60'
          "
          @click="currentIndex = idx"
        >
          <span class="text-[10px] font-semibold text-gray-400 dark:text-dark-400">
            {{ String(idx + 1).padStart(2, '0') }} · {{ sl.layout }}
          </span>
          <span class="mt-0.5 line-clamp-1 text-xs font-medium text-gray-800 dark:text-dark-100">
            {{ sl.title }}
          </span>
        </button>
      </div>
    </div>

    <!-- 全屏路演遮罩（按需异步挂载，支持键盘左右翻页与 ESC 退出） -->
    <PptFullscreenModal
      v-if="fullscreen && currentSlide"
      :deck-title="localDeck.title"
      :deck-subtitle="localDeck.subtitle"
      :slide="currentSlide"
      :current-index="currentIndex"
      :slide-count="slides.length"
      :theme-spec="themeSpec"
      :slide-container-style="slideContainerStyle"
      @prev="currentIndex = Math.max(0, currentIndex - 1)"
      @next="currentIndex = Math.min(slides.length - 1, currentIndex + 1)"
      @close="fullscreen = false"
    />
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收结构化演示文稿 deck 及可选网关凭据 apiKey/chatModel/imageModel
 * [OUTPUT]: 渲染 16:9 多版式幻灯片画布、主题实时换肤、全版式原地编辑、单页 AI 重写/配图、按需全屏路演与 .pptx 导出
 * [POS]: views/user/chat 的演示文稿交互卡片组件，被 ChatMessageList 异步挂载展示
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, defineAsyncComponent, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { PPT_THEMES, type PptDeck, type PptThemeId } from './types'
import { exportDeckToPptx } from './pptExport'
import { illustrateSinglePptSlide, regenerateSinglePptSlide } from './api'

const PptFullscreenModal = defineAsyncComponent(() =>
  import('./PptFullscreenModal.vue').then((m) => m.default)
)

const props = defineProps<{
  deck: PptDeck
  apiKey?: string
  chatModel?: string
  imageModel?: string
}>()

const emit = defineEmits<{
  change: [deck: PptDeck]
}>()

const { t, locale } = useI18n()
const isEn = computed(() => String(locale.value).startsWith('en'))

const localDeck = ref<PptDeck>(JSON.parse(JSON.stringify(props.deck)))
const currentIndex = ref(0)
const inlineEdit = ref(false)
const fullscreen = ref(false)
const exporting = ref(false)
const showNotes = ref(false)
const showRewriteBar = ref(false)
const rewriteInstruction = ref('')
const slideBusy = ref(false)
const slideError = ref('')

watch(
  () => props.deck,
  (next) => {
    localDeck.value = JSON.parse(JSON.stringify(next))
    if (currentIndex.value >= localDeck.value.slides.length) {
      currentIndex.value = Math.max(0, localDeck.value.slides.length - 1)
    }
  },
  { deep: true }
)

const themeList = Object.values(PPT_THEMES)
const activeThemeId = computed<PptThemeId>(() => localDeck.value.theme || 'ocean')
const themeSpec = computed(() => PPT_THEMES[activeThemeId.value] || PPT_THEMES.ocean)
const slides = computed(() => localDeck.value.slides || [])
const currentSlide = computed(() => slides.value[currentIndex.value] || null)

const slideContainerStyle = computed(() => {
  const isCover = currentSlide.value?.layout === 'cover' || currentSlide.value?.layout === 'closing'
  return {
    backgroundColor: isCover ? themeSpec.value.coverBg : themeSpec.value.bg,
    borderColor: themeSpec.value.border
  }
})

function emitDeckChange() {
  emit('change', JSON.parse(JSON.stringify(localDeck.value)))
}

function switchTheme(id: PptThemeId) {
  localDeck.value.theme = id
  emitDeckChange()
}

function addBullet() {
  if (!currentSlide.value) return
  if (!currentSlide.value.bullets) currentSlide.value.bullets = []
  currentSlide.value.bullets.push(t('chatStudio.ppt.newBullet'))
  emitDeckChange()
}

function removeBullet(idx: number) {
  if (!currentSlide.value?.bullets) return
  currentSlide.value.bullets.splice(idx, 1)
  emitDeckChange()
}

function addColumnBullet(col: 'leftBullets' | 'rightBullets') {
  if (!currentSlide.value) return
  if (!currentSlide.value[col]) currentSlide.value[col] = []
  currentSlide.value[col]!.push(t('chatStudio.ppt.newBullet'))
  emitDeckChange()
}

function removeColumnBullet(col: 'leftBullets' | 'rightBullets', idx: number) {
  const list = currentSlide.value?.[col]
  if (!list) return
  list.splice(idx, 1)
  emitDeckChange()
}

async function handleExportPptx() {
  exporting.value = true
  try {
    await exportDeckToPptx(localDeck.value, activeThemeId.value)
  } finally {
    exporting.value = false
  }
}

let slideAbortController: AbortController | null = null

onUnmounted(() => {
  slideAbortController?.abort()
  slideAbortController = null
})

async function handleRewriteSlide() {
  if (!props.apiKey || !props.chatModel || !currentSlide.value || slideBusy.value) return
  const targetIdx = currentIndex.value
  const deckSnapshot: PptDeck = JSON.parse(JSON.stringify(localDeck.value))
  const instruction = rewriteInstruction.value
  slideAbortController?.abort()
  const controller = new AbortController()
  slideAbortController = controller
  slideBusy.value = true
  slideError.value = ''
  try {
    const updated = await regenerateSinglePptSlide({
      apiKey: props.apiKey,
      model: props.chatModel,
      deck: deckSnapshot,
      slideIndex: targetIdx,
      instruction,
      signal: controller.signal
    })
    if (controller.signal.aborted) return
    if (targetIdx >= 0 && targetIdx < localDeck.value.slides.length) {
      localDeck.value.slides.splice(targetIdx, 1, updated)
      rewriteInstruction.value = ''
      showRewriteBar.value = false
      emitDeckChange()
    }
  } catch (err: unknown) {
    if (!controller.signal.aborted) {
      slideError.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    if (slideAbortController === controller) {
      slideAbortController = null
      slideBusy.value = false
    }
  }
}

async function handleIllustrateSlide() {
  if (!props.apiKey || !props.imageModel || !currentSlide.value || slideBusy.value) return
  const targetIdx = currentIndex.value
  const slideSnapshot = JSON.parse(JSON.stringify(currentSlide.value))
  const deckTitle = localDeck.value.title
  slideAbortController?.abort()
  const controller = new AbortController()
  slideAbortController = controller
  slideBusy.value = true
  slideError.value = ''
  try {
    const dataUrl = await illustrateSinglePptSlide({
      apiKey: props.apiKey,
      imageModel: props.imageModel,
      deckTitle,
      slide: slideSnapshot,
      signal: controller.signal
    })
    if (controller.signal.aborted) return
    const resolvedSlide = localDeck.value.slides[targetIdx]
    if (resolvedSlide) {
      resolvedSlide.imageDataUrl = dataUrl
      emitDeckChange()
    }
  } catch (err: unknown) {
    if (!controller.signal.aborted) {
      slideError.value = err instanceof Error ? err.message : String(err)
    }
  } finally {
    if (slideAbortController === controller) {
      slideAbortController = null
      slideBusy.value = false
    }
  }
}
</script>
