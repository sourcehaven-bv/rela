<script setup lang="ts">
import { HalyardApp } from "@sourcehaven/halyard-components";
import { createClient } from "./client";

const client = createClient(location, globalThis.fetch.bind(globalThis));
</script>

<template>
  <HalyardApp :client="client" />
</template>
