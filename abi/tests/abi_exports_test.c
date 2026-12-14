/*
 * Verifies that every non-inline function declared in abi/cfx.h is present in
 * the linked library. Taking each symbol address forces a relocation, so a
 * missing export fails at link time for shared builds and at run time for the
 * address table.
 */

#include <stddef.h>
#include <stdint.h>
#include <stdio.h>

#include "cfx.h"

#define CFX_EXPORT_COUNT 68

static uintptr_t const cfx_export_addresses[CFX_EXPORT_COUNT] = {
    (uintptr_t)&cfx_abi_version,
    (uintptr_t)&cfx_instance_create,
    (uintptr_t)&cfx_instance_release,
    (uintptr_t)&cfx_parse_options_create,
    (uintptr_t)&cfx_parse_options_set_limit,
    (uintptr_t)&cfx_parse_options_release,
    (uintptr_t)&cfx_parse_bytes,
    (uintptr_t)&cfx_parse_syntax_bytes,
    (uintptr_t)&cfx_parse_file,
    (uintptr_t)&cfx_parse_syntax_file,
    (uintptr_t)&cfx_config_release,
    (uintptr_t)&cfx_config_mode,
    (uintptr_t)&cfx_syntax_document_release,
    (uintptr_t)&cfx_syntax_document_mode,
    (uintptr_t)&cfx_syntax_document_revision,
    (uintptr_t)&cfx_config_root,
    (uintptr_t)&cfx_syntax_document_root,
    (uintptr_t)&cfx_value_kind,
    (uintptr_t)&cfx_value_get_string,
    (uintptr_t)&cfx_value_get_integer,
    (uintptr_t)&cfx_value_get_float_bits,
    (uintptr_t)&cfx_value_get_boolean,
    (uintptr_t)&cfx_value_is_null,
    (uintptr_t)&cfx_value_array_length,
    (uintptr_t)&cfx_value_array_at,
    (uintptr_t)&cfx_value_table_lookup,
    (uintptr_t)&cfx_value_get_assertion,
    (uintptr_t)&cfx_path_create,
    (uintptr_t)&cfx_path_release,
    (uintptr_t)&cfx_config_lookup,
    (uintptr_t)&cfx_syntax_document_lookup,
    (uintptr_t)&cfx_table_iterator_create,
    (uintptr_t)&cfx_iterator_next,
    (uintptr_t)&cfx_iterator_destroy,
    (uintptr_t)&cfx_value_builder_create,
    (uintptr_t)&cfx_value_builder_set_string,
    (uintptr_t)&cfx_value_builder_set_integer,
    (uintptr_t)&cfx_value_builder_set_float_bits,
    (uintptr_t)&cfx_value_builder_set_boolean,
    (uintptr_t)&cfx_value_builder_array_append,
    (uintptr_t)&cfx_value_builder_table_set,
    (uintptr_t)&cfx_value_builder_release,
    (uintptr_t)&cfx_config_encode,
    (uintptr_t)&cfx_config_encode_to_buffer,
    (uintptr_t)&cfx_syntax_document_encode,
    (uintptr_t)&cfx_syntax_document_encode_to_buffer,
    (uintptr_t)&cfx_syntax_document_render,
    (uintptr_t)&cfx_syntax_document_render_to_buffer,
    (uintptr_t)&cfx_buffer_data,
    (uintptr_t)&cfx_buffer_copy,
    (uintptr_t)&cfx_buffer_release,
    (uintptr_t)&cfx_syntax_document_replace_scalar,
    (uintptr_t)&cfx_syntax_document_insert_assignment,
    (uintptr_t)&cfx_syntax_document_remove_assignment,
    (uintptr_t)&cfx_syntax_document_create_section,
    (uintptr_t)&cfx_syntax_document_remove_section,
    (uintptr_t)&cfx_syntax_document_append_array_element,
    (uintptr_t)&cfx_syntax_document_remove_array_element,
    (uintptr_t)&cfx_syntax_document_append_array_table_entry,
    (uintptr_t)&cfx_syntax_document_remove_array_table_entry,
    (uintptr_t)&cfx_syntax_document_set_assertion,
    (uintptr_t)&cfx_syntax_document_remove_assertion,
    (uintptr_t)&cfx_error_code,
    (uintptr_t)&cfx_error_message,
    (uintptr_t)&cfx_error_copy_message,
    (uintptr_t)&cfx_error_position,
    (uintptr_t)&cfx_error_first_declaration_position,
    (uintptr_t)&cfx_error_release,
};

int main(void)
{
    size_t index;

    for (index = 0; index < CFX_EXPORT_COUNT; ++index) {
        if (cfx_export_addresses[index] == 0) {
            fprintf(stderr, "cfx C ABI export %zu is unresolved\n", index);
            return 1;
        }
    }
    if (cfx_abi_version() != CFX_ABI_VERSION) {
        fprintf(stderr, "cfx C ABI version %u does not match header version %u\n",
                (unsigned)cfx_abi_version(), (unsigned)CFX_ABI_VERSION);
        return 1;
    }
    printf("verified %d cfx C ABI exports\n", CFX_EXPORT_COUNT);
    return 0;
}
